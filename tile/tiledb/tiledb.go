package tiledb

import (
	"container/heap"
	"crypto/sha512"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"runtime/debug"
	"sort"
	"sync"

	"github.com/andrepxx/location-visualizer/tile"
)

const (
	MAGIC_IMAGEDB      = 0x496d616765444204
	MAGIC_INDEXDB      = 0x496e646578444204
	SIZE_BUFFER        = 8192
	SIZE_HASH          = 64
	SIZE_INDEXDB_ENTRY = 81
	SIZE_LENGTH_FIELD  = 4
	SIZE_MAGIC         = 8
)

/*
 * A handle to an image stored in an image database.
 *
 * An image handle is similar to a file name. However, it is computed from the
 * contents of the image.
 */
type ImageHandle [SIZE_HASH]byte

/*
 * A database storing images and allowing lookup by image handles.
 */
type ImageDatabase interface {
	Cleanup(keep func(ImageHandle) bool) error
	Close() error
	Insert(buf []byte) (ImageHandle, error)
	Open(handle ImageHandle) (tile.Image, error)
	Size() (uint64, error)
}

/*
 * A database mapping OSM tile IDs to image handles.
 */
type IndexDatabase interface {
	ActiveHandles() (map[ImageHandle]struct{}, error)
	Close() error
	Entry(idx uint64) (tile.Id, TileMetadata, error)
	EvictCandidates(minZoom uint8, fraction float64) ([]tile.Id, error)
	Insert(id tile.Id, metadata TileMetadata) error
	Length() (uint64, error)
	Remove(ids []tile.Id) error
	Search(id tile.Id) (uint64, bool)
	Size() (uint64, error)
	Sort() error
}

/*
 * Interface that a storage backing a database will have to implement.
 *
 * Typically, this storage will be a file.
 */
type Storage interface {
	ReadAt(buf []byte, offset int64) (int, error)
	Seek(offset int64, whence int) (int64, error)
	Truncate(size int64) error
	WriteAt(buf []byte, offset int64) (int, error)
}

/*
 * Data structure representing an Image stored in an ImageDatabase.
 */
type imageStruct struct {
	mutex sync.RWMutex
	db    *imageDatabaseStruct
	r     *io.SectionReader
}

/*
 * Closes this Image, releasing a read lock on the ImageDatabase.
 *
 * Any file operation on a closed Image will yield an error. This includes
 * closing an already closed Image.
 *
 * Implements the Close method from io.Closer.
 */
func (this *imageStruct) Close() error {
	errResult := error(nil)
	this.mutex.Lock()
	db := this.db

	/*
	 * Check if image is still open.
	 */
	if db == nil {
		errResult = fmt.Errorf("%s", "Image already closed.")
	} else {
		this.r = nil
		db.mutex.RUnlock()
		this.db = nil
	}

	this.mutex.Unlock()
	return errResult
}

/*
 * Implements the Read method from io.Reader.
 */
func (this *imageStruct) Read(buf []byte) (int, error) {
	bytesRead := int(0)
	errResult := error(nil)
	this.mutex.Lock()
	r := this.r

	/*
	 * Check if image is still open.
	 */
	if r == nil {
		errResult = fmt.Errorf("%s", "Image already closed.")
	} else {
		n, err := r.Read(buf)

		/*
		 * Check if read was successful and pass through EOF.
		 */
		if err == io.EOF {
			errResult = io.EOF
		} else if err != nil {
			msg := err.Error()
			errResult = fmt.Errorf("Error reading from database: %s", msg)
		} else {
			bytesRead = n
		}

	}

	this.mutex.Unlock()
	return bytesRead, errResult
}

/*
 * Implements the ReadAt method from io.ReaderAt.
 */
func (this *imageStruct) ReadAt(buf []byte, offset int64) (int, error) {
	bytesRead := int(0)
	errResult := error(nil)
	this.mutex.RLock()
	r := this.r

	/*
	 * Check if image is still open.
	 */
	if r == nil {
		errResult = fmt.Errorf("%s", "Image already closed.")
	} else {
		n, err := r.ReadAt(buf, offset)

		/*
		 * Check if read was successful.
		 */
		if err != nil {
			msg := err.Error()
			offset64 := uint64(offset)
			errResult = fmt.Errorf("Error reading from database at offset 0x%016x: %s", offset64, msg)
		} else {
			bytesRead = n
		}

	}

	this.mutex.RUnlock()
	return bytesRead, errResult
}

/*
 * Implements the Seek method from io.Seeker.
 */
func (this *imageStruct) Seek(offset int64, whence int) (int64, error) {
	offsetNew := int64(0)
	errResult := error(nil)
	this.mutex.RLock()
	r := this.r

	/*
	 * Check if image is still open.
	 */
	if r == nil {
		errResult = fmt.Errorf("%s", "Image already closed.")
	} else {
		n, err := r.Seek(offset, whence)

		/*
		 * Check if read was successful.
		 */
		if err != nil {
			msg := err.Error()
			offset64 := uint64(offset)
			errResult = fmt.Errorf("Error seeking to offset 0x%016x (whence: %d): %s", offset64, whence, msg)
		} else {
			offsetNew = n
		}

	}

	this.mutex.RUnlock()
	return offsetNew, errResult
}

/*
 * Data structure representing an ImageDatabase.
 *
 * The index points to the offset in the file where the image size is stored.
 */
type imageDatabaseStruct struct {
	mutex sync.RWMutex
	fd    Storage
	index map[ImageHandle]uint64
	size  uint64
}

/*
 * Initialize image database by either writing header to file descriptor (if
 * file is empty) or filling the index by walking the file.
 */
func (this *imageDatabaseStruct) initialize() error {
	errResult := error(nil)
	fd := this.fd

	/*
	 * Verify that file descriptor is not nil.
	 */
	if fd == nil {
		errResult = fmt.Errorf("%s", "File descriptor must not be nil.")
	} else {
		size, errSeekEnd := fd.Seek(0, io.SeekEnd)
		offset, errSeekStart := fd.Seek(0, io.SeekStart)

		/*
		 * Check if determining file size was successful.
		 */
		if (size < 0) || (errSeekEnd != nil) {
			errResult = fmt.Errorf("%s", "Failed to seek to end of file.")
		} else if (offset != 0) || (errSeekStart != nil) {
			errResult = fmt.Errorf("%s", "Failed to seek to beginning of file.")
		} else {
			this.size = uint64(size)

			/*
			 * If file is empty, write header. If file is non-empty but too small, fail.
			 * Otherwise, index file.
			 */
			if size == 0 {
				endian := binary.BigEndian
				w := io.NewOffsetWriter(fd, 0)
				data := uint64(MAGIC_IMAGEDB)
				err := binary.Write(w, endian, data)

				/*
				 * Check if magic number was written to file.
				 */
				if err != nil {
					errResult = fmt.Errorf("%s", "Failed to write magic number to file.")
				}

				size, err = fd.Seek(0, io.SeekEnd)

				/*
				 * Check if we could retrieve size of file.
				 */
				if err != nil {
					errResult = fmt.Errorf("%s", "Failed to obtain size of file.")
				}

				this.size = uint64(size)
			} else if size < SIZE_MAGIC {
				errResult = fmt.Errorf("File too small: Should have at least %d bytes.", SIZE_MAGIC)
			} else {
				endian := binary.BigEndian
				r := io.NewSectionReader(fd, 0, size)
				magic := uint64(0)
				err := binary.Read(r, endian, &magic)

				/*
				 * Verify magic number was read correctly.
				 */
				if err != nil {
					errResult = fmt.Errorf("%s", "Failed to read magic number from file.")
				} else if magic != MAGIC_IMAGEDB {
					errResult = fmt.Errorf("Failed to read magic number from file: Expected 0x%016x, found 0x%016x.", MAGIC_IMAGEDB, magic)
				} else {
					offset += SIZE_MAGIC
					buf := make([]byte, SIZE_BUFFER)
					h := sha512.New()
					bufSum := [SIZE_HASH]byte{}
					index := this.index

					/*
					 * Build index until reaching end of file or an error occurs.
					 */
					for (offset < size) && (errResult == nil) {
						actualOffset, err := r.Seek(offset, io.SeekStart)

						/*
						 * Check if seeking to length field was sucessful.
						 */
						if err != nil {
							errResult = fmt.Errorf("Failed to seek to offset %d (0x%016x).", offset, offset)
						} else if actualOffset != offset {
							errResult = fmt.Errorf("Tried to seek to offset %d (0x%016x), but arrived at %d (0x%016x).", offset, offset, actualOffset, actualOffset)
						} else {
							sizeSection := uint32(0)
							err = binary.Read(r, endian, &sizeSection)

							/*
							 * Check if reading length field was successful.
							 */
							if err != nil {
								errResult = fmt.Errorf("Error reading length field at offset %d (0x%016x).", offset, offset)
							} else {
								offsetSectionStart := uint64(offset)
								offset += SIZE_LENGTH_FIELD
								sizeSectionSigned := int64(sizeSection)
								section := io.LimitReader(r, sizeSectionSigned)
								h.Reset()
								n, err := io.CopyBuffer(h, section, buf)
								offset += n

								/*
								 * Check if section got added to hash.
								 */
								if err != nil {
									errResult = fmt.Errorf("Read error at offset %d (0x%016x) inside section of size %d (0x%08x) starting at offset %d (0x%016x).", offset, offset, sizeSection, sizeSection, offsetSectionStart, offsetSectionStart)
								} else if n != sizeSectionSigned {
									errResult = fmt.Errorf("Read incorrect amount of bytes from section at offset %d (0x%016x). Expected %d (0x%016x), got %d (0x%016x).", offset, offset, sizeSectionSigned, sizeSectionSigned, n, n)
								} else {
									sectionHash := bufSum[:0]
									// h.Sum can write in-place or allocate a new buffer.
									sectionHash = h.Sum(sectionHash)
									m := copy(bufSum[:], sectionHash)

									/*
									 * If resulting hash is smaller than buffer,
									 * zero the rest of the buffer.
									 */
									if m < SIZE_HASH {
										bufToZero := bufSum[m:SIZE_HASH]

										/*
										 * Zero remaining part of buffer.
										 */
										for i := range bufToZero {
											bufToZero[i] = 0
										}

									}

									handle := ImageHandle(bufSum)
									index[handle] = offsetSectionStart
								}

							}

						}

					}

				}

			}

		}

	}

	return errResult
}

/*
 * Cleans up the database by iterating over its entries and presenting their
 * handles to a function, which then decides whether this entry shall be kept
 * (true) or discarded (false).
 *
 * Cleaning up a closed database is an error.
 *
 * I/O errors occuring during cleanup are also reported and might leave the
 * database in an inconsistent / corrupted state.
 */
func (this *imageDatabaseStruct) Cleanup(keep func(ImageHandle) bool) error {
	offsetRead := int64(SIZE_MAGIC)
	offsetWrite := offsetRead
	errResult := error(nil)
	endian := binary.BigEndian
	index := make(map[ImageHandle]uint64)
	this.mutex.Lock()
	fd := this.fd
	sizeDatabase := this.size
	sizeDatabaseSigned := int64(sizeDatabase)
	r := io.NewSectionReader(fd, 0, sizeDatabaseSigned)
	buf := make([]byte, SIZE_BUFFER)
	h := sha512.New()
	bufSum := [SIZE_HASH]byte{}

	/*
	 * Read images until reaching the end of the database or an error occurs.
	 */
	for (offsetRead < sizeDatabaseSigned) && (errResult == nil) {
		currentOffset, err := r.Seek(offsetRead, io.SeekStart)

		/*
		 * Check if seeking was successful.
		 */
		if err != nil {
			errResult = fmt.Errorf("Failed to seek to offset %d (0x%016x).", offsetRead, offsetRead)
		} else if currentOffset != offsetRead {
			errResult = fmt.Errorf("Failed to seek to offset %d (0x%016x). Arrived at offset %d (0x%016x) instead.", offsetRead, offsetRead, currentOffset, currentOffset)
		} else {
			sizeSection := uint32(0)
			err = binary.Read(r, endian, &sizeSection)

			/*
			 * Check if reading length field was successful.
			 */
			if err != nil {
				errResult = fmt.Errorf("Error reading length field at offset %d (0x%016x).", offsetRead, offsetRead)
			} else {
				sizeSectionSigned := int64(sizeSection)
				offsetRead += SIZE_LENGTH_FIELD
				offsetSectionStart := int64(offsetRead)
				section := io.NewSectionReader(fd, offsetSectionStart, sizeSectionSigned)
				h.Reset()
				n, err := io.CopyBuffer(h, section, buf)

				/*
				 * Check if section got added to hash.
				 */
				if err != nil {
					errResult = fmt.Errorf("Read error at offset %d (0x%016x) inside section of size %d (0x%08x) starting at offset %d (0x%016x).", offsetRead, offsetRead, sizeSection, sizeSection, offsetSectionStart, offsetSectionStart)
				} else if n != sizeSectionSigned {
					errResult = fmt.Errorf("Read incorrect amount of bytes from section at offset %d (0x%016x). Expected %d (0x%016x), got %d (0x%016x).", offsetRead, offsetRead, sizeSectionSigned, sizeSectionSigned, n, n)
				} else {
					sectionHash := bufSum[:0]
					// h.Sum can write in-place or allocate a new buffer.
					sectionHash = h.Sum(sectionHash)
					m := copy(bufSum[:], sectionHash)

					/*
					 * If resulting hash is smaller than buffer,
					 * zero the rest of the buffer.
					 */
					if m < SIZE_HASH {
						bufToZero := bufSum[m:SIZE_HASH]

						/*
						 * Zero remaining part of buffer.
						 */
						for i := range bufToZero {
							bufToZero[i] = 0
						}

					}

					handle := ImageHandle(bufSum)
					keepImage := keep(handle)

					/*
					 * Check if we shall keep the image.
					 */
					if keepImage {
						offsetWrite64 := uint64(offsetWrite)
						index[handle] = offsetWrite64

						/*
						 * If offsets match, we can just skip over the image
						 * instead of moving it, since we would just write it
						 * back to its original location anyhow.
						 */
						if currentOffset == offsetWrite {
							offsetWrite += SIZE_LENGTH_FIELD
							offsetWrite += sizeSectionSigned
						} else {
							lengthField := io.NewSectionReader(fd, currentOffset, SIZE_LENGTH_FIELD)
							w := io.NewOffsetWriter(fd, offsetWrite)
							n, err := io.CopyBuffer(w, lengthField, buf)

							/*
							 * Check if length field was copied successfully.
							 */
							if err != nil {
								errResult = fmt.Errorf("Failed to copy length field from offset %d (0x%016x) to offset %d (0x%08x).", offsetSectionStart, offsetSectionStart, offsetWrite, offsetWrite)
							} else if n != SIZE_LENGTH_FIELD {
								errResult = fmt.Errorf("Failed to copy length field from offset %d (0x%016x) to offset %d (0x%08x). Copied %d (0x%08x) bytes.", offsetSectionStart, offsetSectionStart, offsetWrite, offsetWrite, n, n)
							} else {
								offsetWrite += SIZE_LENGTH_FIELD
								offsetInSection, err := section.Seek(0, io.SeekStart)

								/*
								 * Check if an error occured while seeking back
								 * to beginning of the section.
								 */
								if err != nil {
									errResult = fmt.Errorf("Failed to seek back to start of section.")
								} else if offsetInSection != 0 {
									errResult = fmt.Errorf("Failed to seek back to start of section. Arrived at offset %d (0x%016x) in section.", offsetInSection, offsetInSection)
								} else {
									w := io.NewOffsetWriter(fd, offsetWrite)
									n, err := io.CopyBuffer(w, section, buf)

									/*
									 * Check if section was copied successfully.
									 */
									if err != nil {
										errResult = fmt.Errorf("Failed to copy section of size %d (0x%016x) from offset %d (0x%016x) to offset %d (0x%08x).", sizeSection, sizeSection, offsetSectionStart, offsetSectionStart, offsetWrite, offsetWrite)
									} else if n != sizeSectionSigned {
										errResult = fmt.Errorf("Failed to copy section of size %d (0x%016x) from offset %d (0x%016x) to offset %d (0x%08x). Copied %d (0x%08x) bytes.", sizeSection, sizeSection, offsetSectionStart, offsetSectionStart, offsetWrite, offsetWrite, n, n)
									}

									offsetWrite += n
								}

							}

						}

					}

				}

				offsetRead += sizeSectionSigned
			}

		}

	}

	/*
	 * If no error occured so far, finally truncate file.
	 */
	if errResult == nil {
		err := fd.Truncate(offsetWrite)

		/*
		 * Check if file got truncated correctly.
		 */
		if err != nil {
			errResult = fmt.Errorf("Failed to truncate image database to size %d (0x%016x).", offsetWrite, offsetWrite)
		} else {
			offsetWrite64 := uint64(offsetWrite)
			this.size = offsetWrite64
		}

	}

	this.index = index
	this.mutex.Unlock()
	return errResult
}

/*
 * Closes the image database, releasing the associated file descriptor.
 *
 * Closing an image database, which has already been closed, is an error.
 */
func (this *imageDatabaseStruct) Close() error {
	errResult := error(nil)
	this.mutex.Lock()
	fd := this.fd

	/*
	 * If database is already closed, return error, otherwise close file descriptor.
	 */
	if fd == nil {
		errResult = fmt.Errorf("%s", "Image database is already closed.")
	} else {
		this.fd = nil
	}

	this.mutex.Unlock()
	return errResult
}

/*
 * Inserts an image into the database, yielding a handle and, potentially, an
 * error.
 *
 * Inserting an image into the database, which already exists, is not an error,
 * but a no-op.
 *
 * (The new image will not be inserted and looking up the handle will yield the
 * existing image.)
 */
func (this *imageDatabaseStruct) Insert(buf []byte) (ImageHandle, error) {
	hash := sha512.Sum512(buf)
	handle := ImageHandle(hash)
	errResult := error(nil)
	this.mutex.Lock()
	fd := this.fd

	/*
	 * If database is already closed, return error, otherwise write length
	 * information and image data to file descriptor.
	 */
	if fd == nil {
		errResult = fmt.Errorf("%s", "Image database is already closed.")
	} else {
		index := this.index
		_, present := index[handle]

		/*
		 * If image is not already present in the database, it has to be
		 * inserted.
		 */
		if !present {
			offsetLengthField := this.size
			offsetLengthFieldSigned := int64(offsetLengthField)

			/*
			 * Check if offset is still in range.
			 */
			if offsetLengthField > math.MaxInt64 {
				errResult = fmt.Errorf("Offset too large: 0x%016x (Maximum allowed is 0x%016x.)", offsetLengthField, math.MaxInt64)
			} else {
				lengthFieldWriter := io.NewOffsetWriter(fd, offsetLengthFieldSigned)
				dataSize := len(buf)
				dataSize64 := uint64(dataSize)

				/*
				 * Check if data size is still in range.
				 */
				if dataSize64 > math.MaxUint32 {
					errResult = fmt.Errorf("Data size too large: 0x%016x (Maximum allowed is 0x%08x.)", dataSize64, math.MaxUint32)
				} else {
					dataSize32 := uint32(dataSize64)
					endian := binary.BigEndian
					err := binary.Write(lengthFieldWriter, endian, dataSize32)

					/*
					 * Check if length field could be written.
					 */
					if err != nil {
						errResult = fmt.Errorf("Failed to write length field at offset %d (0x%016x).", offsetLengthField, offsetLengthField)
					} else {
						offsetData := offsetLengthField + SIZE_LENGTH_FIELD

						/*
						 * Check if offset is still in range.
						 */
						if offsetData > math.MaxInt64 {
							errResult = fmt.Errorf("Offset too large: 0x%016x (Maximum allowed is 0x%016x.)", offsetData, math.MaxInt64)
						} else {
							offsetDataSigned := int64(offsetData)
							dataWriter := io.NewOffsetWriter(fd, offsetDataSigned)
							bytesWritten, err := dataWriter.Write(buf)

							/*
							 * Check if data was written.
							 */
							if err != nil {
								errResult = fmt.Errorf("Failed to insert image at offset %d (0x%016x).", offsetData, offsetData)
							} else if bytesWritten != dataSize {
								errResult = fmt.Errorf("Failed to insert image at offset %d (0x%016x). Expected %d (0x%016x) bytes written, but was %d (0x%016x).", offsetData, offsetData, dataSize, dataSize, bytesWritten, bytesWritten)
							} else {
								this.index[handle] = offsetLengthField
								this.size = offsetData + dataSize64
							}

						}

					}

				}

			}

			/*
			 * If an error occured, truncate file to original size.
			 */
			if errResult != nil {
				err := fd.Truncate(offsetLengthFieldSigned)

				/*
				 * Check if truncation was successful.
				 */
				if err != nil {
					panic("Failed to truncate image database to original size after incomplete insertion. Database is corrupted!")
				}

				this.size = offsetLengthField
			}

		}

	}

	this.mutex.Unlock()
	return handle, errResult
}

/*
 * Looks up an ImageHandle in the database and returns an Image to it.
 *
 * The Image works similar to a file descriptor, while the ImageHandle works
 * similar to a file name.
 *
 * Looking up the same ImageHandle in the database will yield separate Image
 * objects, each with their own state (opened / closed, file offset, etc.),
 * providing access to the same underlying image data.
 *
 * As long as an Image is open, the database will also be locked for reading,
 * meaning that no concurrent write operations can take place. A pending write
 * operation or a write operation currently taking place, in turn, will prevent
 * more images from being opened.
 *
 * Closing an Image will yield its particular read lock on the database.
 */
func (this *imageDatabaseStruct) Open(handle ImageHandle) (tile.Image, error) {
	result, errResult := tile.Image(nil), error(nil)
	this.mutex.RLock()
	fd := this.fd

	/*
	 * Check if file is open.
	 */
	if fd == nil {
		errResult = fmt.Errorf("%s", "Image database is not open.")
	} else {
		index := this.index
		offsetLength, ok := index[handle]

		/*
		 * Check if image could be looked up.
		 */
		if !ok {
			errResult = fmt.Errorf("%s", "Not found.")
		} else if offsetLength > math.MaxInt64 {
			errResult = fmt.Errorf("Offset 0x%016x too large. (Maximum is 0x%016x.)", offsetLength, math.MaxInt64)
		} else {
			offsetLengthSigned := int64(offsetLength)
			lengthFieldReader := io.NewSectionReader(fd, offsetLengthSigned, SIZE_LENGTH_FIELD)
			endian := binary.BigEndian
			lengthImage := uint32(0)
			err := binary.Read(lengthFieldReader, endian, &lengthImage)

			/*
			 * Check if length field could be read.
			 */
			if err != nil {
				msg := err.Error()
				errResult = fmt.Errorf("Failed to read from offset 0x%016x: %s", offsetLength, msg)
			} else {
				offsetImage := offsetLength + SIZE_LENGTH_FIELD

				/*
				 * Check if offset is in valid range.
				 */
				if offsetImage > math.MaxInt64 {
					errResult = fmt.Errorf("Offset 0x%016x too large. (Maximum is 0x%016x.)", offsetImage, math.MaxInt64)
				} else {
					offsetImageSigned := int64(offsetImage)
					lengthImageSigned := int64(lengthImage)
					imageReader := io.NewSectionReader(fd, offsetImageSigned, lengthImageSigned)

					/*
					 * Create result image.
					 */
					result = &imageStruct{
						db: this,
						r:  imageReader,
					}

				}

			}

		}

	}

	/*
	 * If we do NOT return a reader, the database has to be unlocked.
	 *
	 * Otherwise, it has to stay locked for reading.
	 */
	if result == nil {
		this.mutex.RUnlock()
	}

	return result, errResult
}

/*
 * Returns the size of the image database.
 */
func (this *imageDatabaseStruct) Size() (uint64, error) {
	result := uint64(0)
	errResult := error(nil)
	this.mutex.RLock()
	fd := this.fd

	/*
	 * Check if database is still open.
	 */
	if fd == nil {
		errResult = fmt.Errorf("%s", "Image database is not open.")
	} else {
		result = this.size
	}

	this.mutex.RUnlock()
	return result, errResult
}

/*
 * Creates an image database backed by Storage.
 */
func CreateImageDatabase(fd Storage) (ImageDatabase, error) {
	idx := make(map[ImageHandle]uint64)

	/*
	 * Create image database.
	 */
	db := &imageDatabaseStruct{
		fd:    fd,
		index: idx,
	}

	err := db.initialize()

	/*
	 * If an error occured during initialization, destroy database.
	 */
	if err != nil {
		db = nil
	}

	return db, err
}

/*
 * Data structure representing a candidate for eviction.
 */
type evictCandidateStruct struct {
	id        tile.Id
	timestamp int64
}

/*
 * Data structure representing a heap of eviction candidates.
 */
type evictCandidateHeap []evictCandidateStruct

/*
 * Returns the number of elements in the heap sorted by this sorter.
 *
 * This method is required for implementation of sort.Interface.
 */
func (this evictCandidateHeap) Len() int {
	result := len(this)
	return result
}

/*
 * Decides whether the element with index i must sort before the element with
 * the index j.
 *
 * This method is required for implementation of sort.Interface.
 */
func (this evictCandidateHeap) Less(i int, j int) bool {
	elemI := this[i]
	elemITimestamp := elemI.timestamp
	elemJ := this[j]
	elemJTimestamp := elemJ.timestamp
	result := elemITimestamp < elemJTimestamp
	return result
}

/*
 * Swaps the elements with indices i and j.
 *
 * This method is required for implementation of sort.Interface.
 */
func (this evictCandidateHeap) Swap(i int, j int) {
	elemI := this[i]
	elemJ := this[j]
	elemI, elemJ = elemJ, elemI
	this[i] = elemI
	this[j] = elemJ
}

/*
 * Pushes a new element onto the heap.
 *
 * This method is required for implementation of heap.Interface.
 */
func (this *evictCandidateHeap) Push(x interface{}) {
	candidate := x.(evictCandidateStruct)
	*this = append(*this, candidate)
}

/*
 * Pops the element with the smallest timestamp from the heap.
 *
 * This method is required for implementation of heap.Interface.
 */
func (this *evictCandidateHeap) Pop() interface{} {
	old := *this
	n := len(old)
	lastIdx := n - 1
	candidate := old[lastIdx]
	*this = old[0:lastIdx]
	return candidate
}

/*
 * Data structure representing an entry in the in-memory index.
 */
type indexEntryStruct struct {
	slot        uint64
	timestampMs int64
	handle      ImageHandle
}

/*
 * Data structure representing an entry in IndexDatabase.
 *
 * It maps a tile ID with zoom level, as well as x, y coordinates, to a SHA-512
 * hash of an image and a timestamp in milliseconds since the Epoch.
 *
 * The timestamp shall represent the instant in time when the entry was created
 * or last updated.
 */
type indexDatabaseEntryStruct struct {
	Z           uint8
	X           uint32
	Y           uint32
	TimestampMs int64
	Hash        [SIZE_HASH]byte
}

/*
 * Data structure representing an IndexDatabase.
 */
type indexDatabaseStruct struct {
	mutex sync.RWMutex
	fd    Storage
	index map[tile.Id]indexEntryStruct
}

/*
 * Calculates the offset of an entry in the index database, given an index.
 */
func (this *indexDatabaseStruct) calculateOffset(idx uint64) int64 {
	const MAX_IDX = (math.MaxInt64 - SIZE_MAGIC) / SIZE_INDEXDB_ENTRY
	offset := int64(-1)

	/*
	 * Check if index is in valid range.
	 */
	if idx <= MAX_IDX {
		offset = int64(SIZE_MAGIC + (idx * SIZE_INDEXDB_ENTRY))
	}

	return offset
}

/*
 * Read entry from storage.
 *
 * This function assumes that the database is locked for either reading or writing.
 */
func (this *indexDatabaseStruct) readEntry(fd Storage, idx uint64, entry *indexDatabaseEntryStruct) error {
	result := error(nil)
	offset := this.calculateOffset(idx)

	/*
	 * Check if offset is correct.
	 */
	if offset < 0 {
		result = fmt.Errorf("%s", "Invalid offset")
	} else {
		r := io.NewSectionReader(fd, offset, SIZE_INDEXDB_ENTRY)
		endian := binary.BigEndian
		err := binary.Read(r, endian, entry)

		/*
		 * Check if entry could be read.
		 */
		if err != nil {
			msg := err.Error()
			result = fmt.Errorf("Failed to read from offset 0x%016x: %s", offset, msg)
		}

	}

	return result
}

/*
 * Write entry to storage.
 *
 * This function assumes that the database is locked for writing.
 */
func (this *indexDatabaseStruct) writeEntry(fd Storage, idx uint64, entry *indexDatabaseEntryStruct) error {
	result := error(nil)
	offset := this.calculateOffset(idx)

	/*
	 * Check if offset is correct.
	 */
	if offset < 0 {
		result = fmt.Errorf("%s", "Invalid offset.")
	} else {
		r := io.NewOffsetWriter(fd, offset)
		endian := binary.BigEndian
		err := binary.Write(r, endian, entry)

		/*
		 * Check if entry could be written.
		 */
		if err != nil {
			msg := err.Error()
			result = fmt.Errorf("Failed to write to offset 0x%016x: %s", offset, msg)
		}

	}

	return result
}

/*
 * Returns the number of entries currently stored in storage.
 *
 * This function assumes that the database is locked for either reading or writing.
 */
func (this *indexDatabaseStruct) numEntries(fd Storage) (uint64, error) {
	result := uint64(0)
	errResult := error(nil)
	fileSize, err := this.size(fd)

	/*
	 * Check if an error occured.
	 */
	if err != nil {
		errResult = err
	} else {

		/*
		 * Check if file is too small.
		 */
		if fileSize < SIZE_MAGIC {
			errResult = fmt.Errorf("%s", "File too small.")
		} else {
			fileSize64 := uint64(fileSize)
			dataSize := fileSize64 - SIZE_MAGIC

			/*
			 * Check if data area size is a multiple of entry size.
			 */
			if (dataSize % SIZE_INDEXDB_ENTRY) != 0 {
				errResult = fmt.Errorf("%s", "Size of data area is not a multiple of entry size.")
			} else {
				result = dataSize / SIZE_INDEXDB_ENTRY
			}

		}

	}

	return result, errResult
}

/*
 * Returns number of bytes currently stored in storage.
 *
 * This function assumes that the database is locked for either reading or writing.
 */
func (this *indexDatabaseStruct) size(fd Storage) (uint64, error) {
	result := uint64(0)
	errResult := error(nil)
	offsetSaved, err := fd.Seek(0, io.SeekCurrent)

	/*
	 * Check if we could get the current file offset.
	 */
	if err != nil {
		errResult = fmt.Errorf("%s", "Failed to store current file offset.")
	} else {
		fileSize, err := fd.Seek(0, io.SeekEnd)

		/*
		 * Check if we could seek to the end of the file.
		 */
		if err != nil {
			errResult = fmt.Errorf("%s", "Failed to seek to end of file.")
		} else if fileSize < 0 {
			errResult = fmt.Errorf("%s", "File size is negative.")
		} else {
			offsetRestored, err := fd.Seek(offsetSaved, io.SeekStart)

			/*
			 * Check if we could restore the file offset.
			 */
			if err != nil {
				errResult = fmt.Errorf("%s", "Failed to restore file offset.")
			} else if offsetRestored != offsetSaved {
				errResult = fmt.Errorf("%s", "Restored offset does not match saved offset.")
			} else {
				result = uint64(fileSize)
			}

		}

	}

	return result, errResult
}

/*
 * Collects the image handles of all entries in the index database.
 *
 * Collecting handles from a closed database is an error.
 */
func (this *indexDatabaseStruct) ActiveHandles() (map[ImageHandle]struct{}, error) {
	result := map[ImageHandle]struct{}(nil)
	errResult := error(nil)
	this.mutex.RLock()
	fd := this.fd

	/*
	 * Check if database is still open.
	 */
	if fd == nil {
		errResult = fmt.Errorf("%s", "Index database is not open.")
	} else {
		index := this.index
		handles := make(map[ImageHandle]struct{}, len(index))

		/*
		 * Collect all handles.
		 */
		for _, meta := range index {
			imageHandle := meta.handle
			handles[imageHandle] = struct{}{}
		}

		result = handles
	}

	this.mutex.RUnlock()
	return result, errResult
}

/*
 * Closes the index database, releasing the associated file descriptor.
 *
 * Closing an index database, which has already been closed, is an error.
 */
func (this *indexDatabaseStruct) Close() error {
	errResult := error(nil)
	this.mutex.Lock()
	fd := this.fd

	/*
	 * If database is already closed, return error, otherwise close file descriptor.
	 */
	if fd == nil {
		errResult = fmt.Errorf("%s", "Index database is already closed.")
	} else {
		this.fd = nil
	}

	this.mutex.Unlock()
	return errResult
}

/*
 * Retrieves an entry from the index database by index.
 */
func (this *indexDatabaseStruct) Entry(idx uint64) (tile.Id, TileMetadata, error) {
	tileId := tile.Id{}
	tileMetadata := TileMetadata{}
	errResult := error(nil)
	this.mutex.RLock()
	fd := this.fd
	numEntries, err := this.numEntries(fd)

	/*
	 * Check if number of entries could be retrieved or index is out of range.
	 */
	if err != nil {
		msg := err.Error()
		errResult = fmt.Errorf("Failed to retrieve number of entries from index database: %s", msg)
	} else if idx >= numEntries {
		errResult = fmt.Errorf("Index out of range: %d (database has %d entries)", idx, numEntries)
	} else {
		entry := indexDatabaseEntryStruct{}
		err := this.readEntry(fd, idx, &entry)

		/*
		 * Check if error occured reading entry.
		 */
		if err != nil {
			msg := err.Error()
			errResult = fmt.Errorf("Error occured while reading entry %d from index database: %s", idx, msg)
		} else {
			x := entry.X
			y := entry.Y
			z := entry.Z
			tileId = tile.CreateId(z, x, y)
			timestamp := entry.TimestampMs
			h := entry.Hash
			img := ImageHandle(h)

			/*
			 * Create tile metadata.
			 */
			tileMetadata = TileMetadata{
				handle:      img,
				timestampMs: timestamp,
			}

		}

	}

	this.mutex.RUnlock()
	return tileId, tileMetadata, errResult
}

/*
 * Selects a batch of eviction candidates from the index database.
 *
 * Only tiles with a zoom level greater than or equal to minZoom are
 * considered. The oldest fraction of the candidates (by timestamp) is
 * selected for eviction.
 *
 * Selecting candidates from a closed database is an error.
 */
func (this *indexDatabaseStruct) EvictCandidates(minZoom uint8, fraction float64) ([]tile.Id, error) {
	result := []tile.Id{}
	errResult := error(nil)
	this.mutex.RLock()
	fd := this.fd

	/*
	 * Check if database is still open.
	 */
	if fd == nil {
		errResult = fmt.Errorf("%s", "Index database is not open.")
	} else {
		index := this.index
		candidates := evictCandidateHeap(nil)

		/*
		 * Collect all evictable tiles.
		 */
		for id, meta := range index {
			z := id.Z()
			ts := meta.timestampMs

			/*
			 * Check if tile is evictable.
			 */
			if z >= minZoom {

				/*
				 * Create candidate.
				 */
				candidate := evictCandidateStruct{
					id:        id,
					timestamp: ts,
				}

				candidates = append(candidates, candidate)
			}

		}

		numCandidates := len(candidates)

		/*
		 * Check if there are any candidates.
		 */
		if numCandidates > 0 {
			heap.Init(&candidates)
			candidatesFloat := float64(numCandidates)
			scaledCandidates := candidatesFloat * fraction
			numEvict := int(scaledCandidates)

			/*
			 * Ensure that at least one candidate is evicted.
			 */
			if numEvict < 1 {
				numEvict = 1
			}

			/*
			 * Ensure that there cannot be more evictions than candidates.
			 */
			if numEvict > numCandidates {
				numEvict = numCandidates
			}

			/*
			 * Pop the oldest candidates.
			 */
			for i := 0; i < numEvict; i++ {
				candidate := heap.Pop(&candidates).(evictCandidateStruct)
				candidateId := candidate.id
				result = append(result, candidateId)
			}

		}

	}

	this.mutex.RUnlock()
	return result, errResult
}

/*
 * Inserts an entry, mapping a TileId to TileMetadata, into the database.
 *
 * Inserting an entry for a TileId which already exists overwrites the existing
 * entry.
 */
func (this *indexDatabaseStruct) Insert(id tile.Id, metadata TileMetadata) error {
	x := id.X()
	y := id.Y()
	z := id.Z()
	timestamp := metadata.timestampMs
	handle := metadata.handle
	hash := [64]byte(handle)

	/*
	 * Create entry for index database.
	 */
	entry := indexDatabaseEntryStruct{
		Z:           z,
		X:           x,
		Y:           y,
		TimestampMs: timestamp,
		Hash:        hash,
	}

	this.mutex.Lock()
	fd := this.fd
	index := this.index
	numEntries := uint64(0)
	errNumEntries := error(nil)
	errResult := error(nil)

	// Look up the entry.
	memEntry, found := index[id]
	idx := memEntry.slot

	/*
	 * If not found, append entry to the end.
	 */
	if !found {
		numEntries, errNumEntries = this.numEntries(fd)

		/*
		 * Check if error occured retrieving number of entries.
		 */
		if errNumEntries != nil {
			msg := errNumEntries.Error()
			errResult = fmt.Errorf("Failed to retrieve number of entries from index database: %s", msg)
		} else {
			idx = numEntries
		}

	}

	/*
	 * If we did not encounter an error, write entry to storage.
	 */
	if errNumEntries == nil {
		err := this.writeEntry(fd, idx, &entry)

		/*
		 * Check if error occured writing entry.
		 */
		if err != nil {
			msg := err.Error()
			errResult = fmt.Errorf("Failed to write entry %d to index database: %s", idx, msg)
		} else {

			/*
			 * Create index entry.
			 */
			entry := indexEntryStruct{
				slot:        idx,
				timestampMs: timestamp,
				handle:      handle,
			}

			index[id] = entry
		}

	}

	this.mutex.Unlock()
	return errResult
}

/*
 * Returns the number of entries in this index database.
 */
func (this *indexDatabaseStruct) Length() (uint64, error) {
	this.mutex.RLock()
	fd := this.fd
	numEntries, err := this.numEntries(fd)
	this.mutex.RUnlock()
	numEntries64 := uint64(numEntries)
	return numEntries64, err
}

/*
 * Removes a batch of entries from the index database by swapping with the last
 * entry and a single truncation of the underlying file.
 *
 * Removing from a closed database is an error.
 */
func (this *indexDatabaseStruct) Remove(ids []tile.Id) error {
	errResult := error(nil)
	this.mutex.Lock()
	fd := this.fd

	/*
	 * Check if database is still open.
	 */
	if fd == nil {
		errResult = fmt.Errorf("%s", "Index database is not open.")
	} else {
		index := this.index
		numEntries, errNumEntries := this.numEntries(fd)

		/*
		 * Check if number of entries could be retrieved.
		 */
		if errNumEntries != nil {
			msg := errNumEntries.Error()
			errResult = fmt.Errorf("Failed to retrieve number of entries from index database: %s", msg)
		} else {
			for _, id := range ids {
				meta, found := index[id]

				/*
				 * Check if entry exists in the index and no error occured so far.
				 */
				if found && (errResult == nil) {
					lastSlot := numEntries - 1

					/*
					 * If the entry is not already at the last slot, swap it
					 * with the entry at the last slot.
					 */
					if meta.slot != lastSlot {
						lastEntry := indexDatabaseEntryStruct{}
						errRead := this.readEntry(fd, lastSlot, &lastEntry)

						/*
						 * Check if entry could be read.
						 */
						if errRead != nil {
							msg := errRead.Error()
							errResult = fmt.Errorf("Failed to read entry %d from index database: %s", lastSlot, msg)
						} else {
							errWrite := this.writeEntry(fd, meta.slot, &lastEntry)

							/*
							 * Check if entry could be written.
							 */
							if errWrite != nil {
								msg := errWrite.Error()
								errResult = fmt.Errorf("Failed to write entry %d to index database: %s", meta.slot, msg)
							} else {
								z := lastEntry.Z
								x := lastEntry.X
								y := lastEntry.Y
								movedId := tile.CreateId(z, x, y)
								movedMeta, _ := index[movedId]
								metaSlot := meta.slot
								movedMeta.slot = metaSlot
								index[movedId] = movedMeta

							}

						}

					}

					delete(index, id)
					numEntries--
				}

			}

			/*
			 * Check if no error occured so far.
			 */
			if errResult == nil {
				newSize := SIZE_MAGIC + (numEntries * SIZE_INDEXDB_ENTRY)
				newSize64 := int64(newSize)
				err := fd.Truncate(newSize64)

				/*
				 * Check if file got truncated correctly.
				 */
				if err != nil {
					msg := err.Error()
					errResult = fmt.Errorf("Failed to truncate index database to size %d: %s", newSize, msg)
				}

			}

		}

	}

	this.mutex.Unlock()
	return errResult
}

/*
 * Looks up an entry in the index database by TileId.
 *
 * Returns the index of the entry and a boolean value indicating whether it was
 * found in the database.
 */
func (this *indexDatabaseStruct) Search(id tile.Id) (uint64, bool) {
	idx := uint64(0)
	found := false
	this.mutex.RLock()
	index := this.index
	entry, ok := index[id]
	idx = entry.slot
	found = ok
	this.mutex.RUnlock()
	return idx, found
}

/*
 * Returns the size of the index database.
 */
func (this *indexDatabaseStruct) Size() (uint64, error) {
	this.mutex.RLock()
	fd := this.fd
	result, err := this.size(fd)
	this.mutex.RUnlock()
	return result, err
}

/*
 * Sorts entries in the database by (ascending) tile ID (in the order Z, X, Y)
 * using a stable sorting algorithm.
 *
 * If the database is closed, this is a no-op.
 *
 * This temporarily locks the database for write access.
 */
func (this *indexDatabaseStruct) Sort() error {
	result := error(nil)
	this.mutex.Lock()
	fd := this.fd

	/*
	 * Only sort database if it is still open.
	 */
	if fd != nil {
		result = this.sort()
	}

	errIndex := this.buildIndex(fd)

	/*
	 * If no error occured during sorting, but an error occured during
	 * indexing, report the latter.
	 */
	if (result == nil) && (errIndex != nil) {
		result = errIndex
	}

	this.mutex.Unlock()
	return result
}

/*
 * Build (or rebuild) index mapping tile IDs to offsets in the file.
 */
func (this *indexDatabaseStruct) buildIndex(fd Storage) error {
	errResult := error(nil)

	/*
	 * Verify that file descriptor is not nil.
	 */
	if fd == nil {
		errResult = fmt.Errorf("%s", "File descriptor must not be nil.")
	} else {
		size, errSeekEnd := fd.Seek(0, io.SeekEnd)
		offset, errSeekStart := fd.Seek(0, io.SeekStart)

		/*
		 * Check if determining file size was successful.
		 */
		if (size < 0) || (errSeekEnd != nil) {
			errResult = fmt.Errorf("%s", "Failed to seek to end of file.")
		} else if (offset != 0) || (errSeekStart != nil) {
			errResult = fmt.Errorf("%s", "Failed to seek to beginning of file.")
		} else {

			/*
			 * Verify that file is large enough to hold magic number.
			 */
			if size < SIZE_MAGIC {
				errResult = fmt.Errorf("File too small: Should have at least %d bytes.", SIZE_MAGIC)
			} else {
				endian := binary.BigEndian
				r := io.NewSectionReader(fd, 0, size)
				magic := uint64(0)
				err := binary.Read(r, endian, &magic)

				/*
				 * Verify magic number was read correctly.
				 */
				if err != nil {
					errResult = fmt.Errorf("%s", "Failed to read magic number from file.")
				} else if magic != MAGIC_INDEXDB {
					errResult = fmt.Errorf("Failed to read magic number from file: Expected 0x%016x, found 0x%016x.", MAGIC_INDEXDB, magic)
				} else {
					offset += SIZE_MAGIC
					index := make(map[tile.Id]indexEntryStruct)
					entry := indexDatabaseEntryStruct{}
					numEntriesRead := uint64(0)

					/*
					 * Build index until reaching end of file or an error occurs.
					 */
					for (offset < size) && (errResult == nil) {
						actualOffset, err := r.Seek(offset, io.SeekStart)

						/*
						 * Check if seeking to length field was sucessful.
						 */
						if err != nil {
							errResult = fmt.Errorf("Failed to seek to offset %d (0x%016x).", offset, offset)
						} else if actualOffset != offset {
							errResult = fmt.Errorf("Tried to seek to offset %d (0x%016x), but arrived at %d (0x%016x).", offset, offset, actualOffset, actualOffset)
						} else {
							err := binary.Read(r, endian, &entry)

							/*
							 * Check if entry could be read from database.
							 */
							if err != nil {
								msg := err.Error()
								errResult = fmt.Errorf("Failed to read entry %d from offset %d (0x%016x): %s", numEntriesRead, offset, offset, msg)
							} else {
								entryZ := entry.Z
								entryX := entry.X
								entryY := entry.Y
								tileId := tile.CreateId(entryZ, entryX, entryY)

								/*
								 * Create in-memory entry.
								 */
								indexEntry := indexEntryStruct{
									slot:        numEntriesRead,
									timestampMs: entry.TimestampMs,
									handle:      ImageHandle(entry.Hash),
								}

								index[tileId] = indexEntry
								numEntriesRead++
								offset += SIZE_INDEXDB_ENTRY
							}

						}

					}

					this.index = index
				}

			}

		}

	}

	return errResult
}

/*
 * Initialize index database by either writing header to file descriptor (if
 * file is empty) or filling the index by walking the file.
 */
func (this *indexDatabaseStruct) initialize() error {
	errResult := error(nil)
	fd := this.fd

	/*
	 * Verify that file descriptor is not nil.
	 */
	if fd == nil {
		errResult = fmt.Errorf("%s", "File descriptor must not be nil.")
	} else {
		size, errSeekEnd := fd.Seek(0, io.SeekEnd)
		offset, errSeekStart := fd.Seek(0, io.SeekStart)

		/*
		 * Check if determining file size was successful.
		 */
		if (size < 0) || (errSeekEnd != nil) {
			errResult = fmt.Errorf("%s", "Failed to seek to end of file.")
		} else if (offset != 0) || (errSeekStart != nil) {
			errResult = fmt.Errorf("%s", "Failed to seek to beginning of file.")
		} else {

			/*
			 * If file is empty, write header. Otherwise, index file.
			 */
			if size == 0 {
				endian := binary.BigEndian
				w := io.NewOffsetWriter(fd, 0)
				data := uint64(MAGIC_INDEXDB)
				err := binary.Write(w, endian, data)

				/*
				 * Check if magic number was written to file.
				 */
				if err != nil {
					errResult = fmt.Errorf("%s", "Failed to write magic number to file.")
				}

			} else {
				errResult = this.buildIndex(fd)
			}

		}

	}

	return errResult
}

/*
 * Internal sorting function.
 *
 * Converts panic into proper error handling.
 *
 * Assumes that the database is locked for writing.
 */
func (this *indexDatabaseStruct) sort() (err error) {

	/*
	 * Sorting may panic, for example on I/O errors.
	 */
	defer func() {
		r := recover()

		/*
		 * Check if panic occured during sorting.
		 */
		if r != nil {
			msg, ok := r.(string)

			/*
			 * Check if string was passed to panic.
			 */
			if ok {
				err = fmt.Errorf("Error during sorting: %s", msg)
			} else {
				err = fmt.Errorf("Unknown error during sorting.")
				stack := debug.Stack()
				fmt.Printf("%s\n", string(stack))
			}

		}

	}()

	/*
	 * Create database accessor for the sort algorithm.
	 */
	sorter := indexDatabaseSorterStruct{
		db: this,
	}

	sort.Stable(&sorter)
	return
}

/*
 * Creates an index database backed by Storage.
 */
func CreateIndexDatabase(fd Storage) (IndexDatabase, error) {
	idx := make(map[tile.Id]indexEntryStruct)

	/*
	 * Create index database.
	 */
	db := &indexDatabaseStruct{
		fd:    fd,
		index: idx,
	}

	err := db.initialize()

	/*
	 * If an error occured during initialization, destroy database.
	 */
	if err != nil {
		db = nil
	}

	return db, err
}

/*
 * Data structure for sorting the index database.
 */
type indexDatabaseSorterStruct struct {
	db *indexDatabaseStruct
}

/*
 * Returns the number of elements in the database sorted by this sorter.
 *
 * This method is required for implementation of sort.Interface.
 *
 * The underlying database is locked for write access during sorting.
 */
func (this *indexDatabaseSorterStruct) Len() int {
	result := int(0)
	db := this.db

	/*
	 * Make sure we reference a database.
	 */
	if db == nil {
		panic("Database does not exist.")
	} else {
		fd := db.fd

		/*
		 * Make sure database is open.
		 */
		if fd == nil {
			panic("Database is not open.")
		} else {
			numEntries, err := db.numEntries(fd)

			/*
			 * Make sure we got the number of entries.
			 */
			if err != nil {
				errMsg := err.Error()
				customErrMsg := fmt.Sprintf("Error obtaining number of entries: %s", errMsg)
				panic(customErrMsg)
			} else if numEntries > math.MaxInt {
				panic("Database is too large to be sorted on this architecture.")
			} else {
				result = int(numEntries)
			}

		}

	}

	return result
}

/*
 * Decide whether the element with index i must sort before the element with
 * the index j.
 *
 * This method is required for implementation of sort.Interface.
 *
 * The underlying database is locked for write access during sorting.
 */
func (this *indexDatabaseSorterStruct) Less(i int, j int) bool {
	result := false
	db := this.db

	/*
	 * Make sure we reference a database.
	 */
	if db == nil {
		panic("Database does not exist.")
	} else {
		fd := db.fd

		/*
		 * Make sure database is open.
		 */
		if fd == nil {
			panic("Database is not open.")
		} else {
			numEntries64, err := db.numEntries(fd)

			/*
			 * Make sure we got the number of entries.
			 */
			if err != nil {
				errMsg := err.Error()
				customErrMsg := fmt.Sprintf("Error obtaining number of entries: %s", errMsg)
				panic(customErrMsg)
			} else if numEntries64 > math.MaxInt {
				panic("Database is too large to be sorted on this architecture.")
			} else {
				numEntries := int(numEntries64)

				/*
				 * Prevent out-of-bounds access.
				 */
				if ((i < 0) || (i >= numEntries)) || ((j < 0) || (j >= numEntries)) {
					msg := fmt.Sprintf("Index pair (%d, %d) out of bounds. (There are %d elements.)", i, j, numEntries)
					panic(msg)
				} else {
					i64 := uint64(i)
					j64 := uint64(j)
					entryI := indexDatabaseEntryStruct{}
					entryJ := indexDatabaseEntryStruct{}
					errI := db.readEntry(fd, i64, &entryI)
					errJ := db.readEntry(fd, j64, &entryJ)

					/*
					 * Make sure that we read both values.
					 */
					if errI != nil {
						msg := errI.Error()
						customMsg := fmt.Sprintf("Failed to read entry %d: %s", i64, msg)
						panic(customMsg)
					} else if errJ != nil {
						msg := errJ.Error()
						customMsg := fmt.Sprintf("Failed to read entry %d: %s", j64, msg)
						panic(customMsg)
					} else {
						zi := entryI.Z
						zj := entryJ.Z
						xi := entryI.X
						xj := entryJ.X
						yi := entryI.Y
						yj := entryJ.Y
						result = (zi < zj) || ((zi == zj) && (xi < xj)) || ((zi == zj) && (xi == xj) && (yi < yj))
					}

				}

			}

		}

	}

	return result
}

/*
 * Swap the elements with indices i and j.
 *
 * This method is required for implementation of sort.Interface.
 *
 * The underlying database is locked for write access during sorting.
 */
func (this *indexDatabaseSorterStruct) Swap(i int, j int) {
	db := this.db

	/*
	 * Make sure we reference a database.
	 */
	if db == nil {
		panic("Database does not exist.")
	} else {
		fd := db.fd

		/*
		 * Make sure database is open.
		 */
		if fd == nil {
			panic("Database is not open.")
		} else {
			numEntries64, err := db.numEntries(fd)

			/*
			 * Make sure we got the number of entries.
			 */
			if err != nil {
				errMsg := err.Error()
				customErrMsg := fmt.Sprintf("Error obtaining number of entries: %s", errMsg)
				panic(customErrMsg)
			} else if numEntries64 > math.MaxInt {
				panic("Database is too large to be sorted on this architecture.")
			} else {
				numEntries := int(numEntries64)

				/*
				 * Prevent out-of-bounds access.
				 */
				if ((i < 0) || (i >= numEntries)) || ((j < 0) || (j >= numEntries)) {
					msg := fmt.Sprintf("Index pair (%d, %d) out of bounds. (There are %d elements.)", i, j, numEntries)
					panic(msg)
				} else {
					i64 := uint64(i)
					j64 := uint64(j)
					entryI := indexDatabaseEntryStruct{}
					entryJ := indexDatabaseEntryStruct{}
					errReadI := db.readEntry(fd, i64, &entryI)
					errReadJ := db.readEntry(fd, j64, &entryJ)

					/*
					 * Make sure that we read both values.
					 */
					if errReadI != nil {
						msg := errReadI.Error()
						customMsg := fmt.Sprintf("Failed to read entry %d: %s", i64, msg)
						panic(customMsg)
					} else if errReadJ != nil {
						msg := errReadJ.Error()
						customMsg := fmt.Sprintf("Failed to read entry %d: %s", j64, msg)
						panic(customMsg)
					} else {
						// Swap entries: Write former entry "J" at offset of entry "I".
						errWriteI := db.writeEntry(fd, i64, &entryJ)

						/*
						 * Check if write error occured writing entry I.
						 */
						if errWriteI != nil {
							msg := errWriteI.Error()
							customMsg := fmt.Sprintf("Failed to write entry %d: %s", i64, msg)
							panic(customMsg)
						} else {
							// Swap entries: Write former entry "I" at offset of entry "J".
							errWriteJ := db.writeEntry(fd, j64, &entryI)

							/*
							 * Check if write error occured writing entry J.
							 */
							if errWriteJ != nil {
								msg := errWriteJ.Error()
								customMsg := fmt.Sprintf("Failed to write entry %d: %s", i64, msg)
								panic(customMsg)
							}

						}

					}

				}

			}

		}

	}

}

/*
 * Data structure representing metadata of a tile.
 */
type TileMetadata struct {
	handle      ImageHandle
	timestampMs int64
}

/*
 * Returns the ImageHandle associated with this tile for lookup in
 * ImageDatabase.
 */
func (this *TileMetadata) Handle() ImageHandle {
	result := this.handle
	return result
}

/*
 * Returns the timestamp in milliseconds since the Epoch associated with this
 * entry in the IndexDatabase.
 *
 * This will usually be the time of the last update to this entry.
 */
func (this *TileMetadata) TimestampMs() int64 {
	result := this.timestampMs
	return result
}

/*
 * Create tile metadata structure.
 *
 * The timestamp is expected in milliseconds since the Epoch and will represent
 * the time when the entry was created (or last updated).
 */
func CreateTileMetadata(timestampMs int64, handle ImageHandle) TileMetadata {

	/*
	 * Create tile metadata.
	 */
	m := TileMetadata{
		handle:      handle,
		timestampMs: timestampMs,
	}

	return m
}
