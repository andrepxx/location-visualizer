# Changelog

All notable changes to this project will be documented in this file.

The format is based on Keep a Changelog, and this project adheres to Semantic Versioning.

## 1.18.7 - 2027-01-02

### Changed

- **Internal:** Add a release subdirectory with scripts to generate release notes, changelogs, and publish GitHub releases.
- **Internal:** Add a "dist" target to the Makefile for creating binary distribution packages.

## 1.18.6 - 2027-01-01

### Changed

- **Docs:** Fix typo in README.md.

## 1.18.5 - 2026-12-31

### Changed

- **Docs:** Update documentation.

## 1.18.4 - 2026-12-30

### Changed

- **UI:** Add optional crosshair in the middle of the map view for accurate selection.
- **UI:** Update coordinates in sidebar during map drags, not just after drag finishes.
- **UI:** Improve UI event handling to reduce jerkiness, especially with sensor updates happening concurrently with user interactions.
- **UI:** Flash login screen animation in red upon login failure for improved feedback to user.
- **Internal:** Improve general UI code structure.

## 1.18.3 - 2026-12-29

### Fixed

- Improve nil-safety of the Prometheus metrics handler.

## 1.18.2 - 2026-12-29

### Changed

- **UI:** Improve login screen visuals.

## 1.18.1 - 2026-12-29

### Changed

- **API:** Add size of activity and user database to metrics.

## 1.18.0 - 2026-12-29

### Added

- Implement tile cache size bound with automatic eviction, disabled by default and requiring explicit configuration to enable.

### Changed

- **Docs:** Update README.md to document the tile cache eviction feature.

## 1.17.7 - 2026-12-28

### Changed

- **Internal:** Fix comment in TileDB implementation.

## 1.17.6 - 2026-12-28

### Fixed

- Fix subtle bug during tile database cleanup that could leave file size and write pointer in an inconsistent state after evicting images.

## 1.17.5 - 2026-12-27

### Changed

- **API:** Include Prometheus port in the default configuration.

## 1.17.4 - 2026-12-27

### Changed

- **API:** Add metric for total requests served.

## 1.17.3 - 2026-12-27

### Changed

- **API:** Include statistics from tile, location, and activity databases in Prometheus metrics.
- **API:** Include web server statistics in Prometheus metrics, covering total requests, in-flight file and API requests, and redirects.
- **Internal:** Extend database interfaces to enable observability.

## 1.17.2 - 2026-12-27

### Changed

- **Internal:** Fix comment.

## 1.17.1 - 2026-12-26

### Changed

- **Docs:** Fix typos in documentation.

## 1.17.0 - 2026-12-26

### Added

- Add Prometheus integration for metrics collection and monitoring.

## 1.16.3 - 2026-12-26

### Fixed

- Correct map scroll behaviour by adjusting for newer browser APIs that fire on every pixel scrolled instead of every notch, preventing excessively fast zoom.

## 1.16.2 - 2026-12-26

### Added

- Allow servers without static file serving by configuring an empty path for `webroot`.

### Changed

- **Internal:** Allow concurrent method invocation on the server.

### Fixed

- Handle graceful shutdown correctly.

## 1.16.1 - 2026-12-25

### Changed

- **Docs:** Add new tutorials document and update README.md.

## 1.16.0 - 2026-12-23

### Added

- Enhance online user and permissions management with new administrative operations for creating and removing users, credentials, and keys, and changing a user's permissions.
- Enable sessions to be invalidated by user or name upon credential changes.
- Allow passwords to be removed from a user account, disabling password-based login.

### Changed

- **API:** Replace `clear-password` (setting an empty password) operation with `remove-password` (removing password information, disabling password-based login) operation in controller and CLI.
- **Docs:** Update README to reflect newly introduced operations.
- **Internal:** Introduce new constants for decimal and hexadecimal base in controller.
- **Internal:** Correct naming of administrative handler functions in controller.

### Fixed

- Improve error messages and stdout/stderr handling in client/controller.

### Security

- Assign a random salt to newly-created users even without a password hash to prevent information leakage.
- Implement safeguards preventing administrative users from revoking their own `admin` permission or removing their last credential.

## 1.15.19 - 2026-12-07

### Changed

- **Docs:** Fix minor mistakes in the documentation.

## 1.15.18 - 2026-12-07

### Changed

- **Docs:** Fix minor mistakes in the documentation.

## 1.15.17 - 2026-12-05

### Changed

- **Docs:** Fix minor mistakes in the documentation.

## 1.15.16 - 2026-12-05

### Changed

- **Docs:** Move descriptions above screenshots in README.md.

## 1.15.15 - 2026-12-05

### Changed

- **Docs:** Add screenshots to the project and to README.md.

## 1.15.14 - 2026-12-01

### Changed

- **UI:** Increase the hit radius for the sidebar tab to improve usability on touch devices and desktop.

## 1.15.13 - 2026-12-01

### Changed

- **UI:** Prevent on-screen keyboard from changing viewport size on mobile devices.

## 1.15.12 - 2026-11-29

### Changed

- **Docs:** Add section about `systemd` integration to README.md.

## 1.15.11 - 2026-11-28

### Changed

- **UI:** Correct DOM manipulation during activity display.
- **UI:** Reset more state during logout.
- **Internal:** Attach GeoDB event listeners during initialization.
- **Internal:** Ensure consistent termination of function assignments.
- **Internal:** Remove redundant state transitions during Ajax request processing.

### Fixed

- Correct CSS style selectors.

## 1.15.10 - 2026-11-28

### Fixed

- Replace DataURL with OffscreenCanvas to improve performance and avoid a data race.

## 1.15.9 - 2026-11-28

### Fixed

- Prevent live marker updates from interrupting mouse or touch gestures.

## 1.15.8 - 2026-11-27

### Changed

- **UI:** Improve UI code, especially for mobile devices.

## 1.15.7 - 2026-11-27

### Fixed

- Fix file descriptor leaks in client and controller.
- Fix index parsing in `remove-public-key` and `show-public-key` CLI commands to use decimal base instead of hexadecimal.
- Fix logical operator in frontend code.
- Improve locking behaviour in frontend code.

## 1.15.6 - 2026-11-27

### Fixed

- Prevent inconsistent renders by locking the geo database during rendering, ensuring concurrent write operations do not interfere with read operations.

## 1.15.5 - 2026-11-27

### Changed

- **UI:** Improve usability of visualization on mobile devices.

## 1.15.4 - 2026-11-27

### Fixed

- Fail on errors during position manager initialization.

## 1.15.3 - 2026-11-25

### Changed

- **Internal:** Normalize whitespace in `locviz.js`.

### Fixed

- Make geographical database deduplication more reliable.

## 1.15.2 - 2026-11-24

### Changed

- **UI:** Change live position timestamp format to always display millisecond precision with exactly three decimal places.

## 1.15.1 - 2026-11-23

### Added

- Implement display of live sensor positions on the map.

## 1.15.0 - 2026-11-22

### Added

- Add live sensor position reporting, including a new `live` package for data structures, position manager in the controller, and automatic position updates on coordinate submission.
- Add `get-live-position` handler to expose most recent sensor positions to clients.

### Changed

- **UI:** Display most recent sensor positions in a dialog with textual representation.
- **API:** Add `get-live-position` permission to allow users to obtain live positions.
- **Docs:** Update documentation to reflect live sensor position functionality.

## 1.14.14 - 2026-11-04

### Fixed

- Improve control flow, parsing, and error handling in the controller, especially during activity group insertions and edits.
- Fix comments and error messages in the controller.

## 1.14.13 - 2026-10-31

### Fixed

- Correct variable naming in the controller package.
- Fix resource closing and response parsing in the remote package.
- Fix file descriptor handling in the webserver package.

## 1.14.12 - 2026-10-29

### Changed

- **Docs:** Improve communications protocol documentation.
- **Docs:** Improve data format documentation.

## 1.14.11 - 2026-10-28

### Fixed

- Resolve UI issue regarding inertness upon activity import.

## 1.14.10 - 2026-10-28

### Changed

- **Docs:** Add config file path to README.md.

## 1.14.9 - 2026-10-28

### Changed

- **Docs:** Improve documentation.

## 1.14.8 - 2026-10-24

### Changed

- **UI:** Improve JavaScript UI handling.

## 1.14.7 - 2026-10-23

### Changed

- **Docs:** Add documentation for the `admin-show-public-key[-pk]` command to README.md.

## 1.14.6 - 2026-10-18

### Changed

- **Internal:** Remove non-existing `test` target from Makefile.

## 1.14.5 - 2026-10-18

### Fixed

- Improve certificate handling in CLI client.

## 1.14.4 - 2026-10-17

### Fixed

- Prevent application from starting when loading activity data fails, avoiding accidental overwrites of unparsed data and enabling safer future modifications to the activity data file format.

## 1.14.3 - 2026-10-17

### Fixed

- Fix EOF handling during tile imports from tarball.

## 1.14.2 - 2026-10-17

### Fixed

- Fix bugs in online user management.

## 1.14.1 - 2026-10-17

### Fixed

- Fix bugs in online user management.

## 1.14.0 - 2026-10-17

### Added

- Add "online" user, permission, and key management with a new `admin` permission level for management tasks.
- Implement admin-related CLI commands for user and key management, extending the controller/client and remote packages.

### Changed

- **API:** Add server-side handling for admin commands in the controller package.
- **Internal:** Factor out common client-server data structures into a new `controller/communication` package.
- **Docs:** Update README.md to document the new user, permission, and key management functionality.

## 1.13.6 - 2026-09-25

### Changed

- **Docs:** Describe client configuration for HTTP POST instead of GET method.

### Fixed

- Improve nil-safety in the `publickey` package.
- Fix typo in the `session` package.
- Fix recalculation of device token and incorrect variable shadowing in the `user` package.
- Fix typo and incorrect error message in the `controller` package.
- Fix incorrect error message in the `geocsv` package.
- Fix incorrect state machine constant in the `geodb` package.
- Fix swapped latitude and longitude field reads in the `opengeodb` package.
- Improve error handling in the `tileutil` package.
- Remove unused variable in client-side JavaScript code.

## 1.13.5 - 2026-09-08

### Changed

- **Internal:** Add generator for OpenGraph image.
- **Internal:** Format logo code.

## 1.13.4 - 2026-09-07

### Changed

- **Docs:** Add project logo to README.

## 1.13.3 - 2026-04-22

### Fixed

- Fix a few subtle bugs.

## 1.13.2 - 2026-03-08

### Changed

- **Internal:** Fix comments in tile server and client implementations.

### Fixed

- Fix locking bug when creating user in auth module.
- Wait on SIGINT or SIGTERM instead of stdin for graceful shutdown.

## 1.13.1 - 2026-03-06

### Changed

- **Docs:** Correct typos and mistakes in README.md and communication protocol specification.
- **Internal:** Fix inconsistent whitespace and correct a comment.

### Fixed

- Fix potential nil dereference in client on PEM decoding.

## 1.13.0 - 2025-10-22

### Added

- Add support for public-key authentication using RSA-PSS, including storage of RSA public keys in PKCS#1 or PKIX representation in user accounts.
- Add server-side commands for public-key management.
- Add CLI client commands for public-key based authentication.

### Changed

- **Docs:** Update data format and OpenGeoDB documentation for better clarity.
- **Docs:** Integrate standalone Q&A document into README.md and improve existing sections.

### Fixed

- Resolve several small bugs and improvements regarding CLI interaction and synchronization/locking.

## 1.12.0 - 2025-10-18

### Added

- Implement device tokens for easier integration with third-party applications and devices.

### Changed

- **API:** Improve web server integration by allowing status codes other than HTTP 200 OK from CGI calls.
- **Docs:** Add specification for communication protocol.
- **Docs:** Update data format documentation to add more context.
- **Docs:** Update and improve documentation for better clarity and automated tool comprehension.
- **Docs:** Remove standalone Q&A document and integrate information into README.md.
- **Docs:** Fix README.md by adding missing 'A:' labels to answers.
- **Docs:** Improve README by adding clarifications regarding OpenGeoDB format.
- **Internal:** Remove unused variable from Makefile.

### Fixed

- Correct typo in README.md.

## 1.11.3 - 2025-09-27

### Added

- Read user agent string from configuration file.

### Changed

- **Internal:** Clean up data structures.

### Security

- Implement certificate validation in CLI client.

## 1.11.2 - 2025-09-27

### Added

- Implement data import via CLI client.

### Changed

- **Docs:** Update README.md.

### Fixed

- Apply small fixes and improvements in multipart reader.

## 1.11.1 - 2025-05-18

### Changed

- **Docs:** Fix documentation in README.md.

## 1.11.0 - 2025-05-16

### Added

- Add initial command-line client.
- Implement mechanism to safely clear geographical database from within web interface and add separate `geodb-clear` permission.

### Changed

- **API:** Rename `binary` file format to `opengeodb` for consistent naming.
- **Internal:** Rework `filter` and `geoutil` modules to make use of new Go features regarding timestamp handling.

### Fixed

- Fix bug in session handling.
- Fix required Go version.

## 1.10.0 - 2024-12-01

### Added

- Add support for clearing the geographical database using a SHA-512 hash of the OpenGeoDB contents to prevent accidental deletion.

### Changed

- **UI:** Update the web interface to allow users to perform the database clear action and provide the required hash value.
- **Docs:** Update README to document the new database clearing functionality.

## 1.9.0 - 2024-11-21

### Added

- Add support for importing data in OpenGeoDB format.

### Changed

- **UI:** Add UI options for selecting OpenGeoDB format during import.
- **UI:** Update descriptions of existing export formats to match their respective import options.
- **Docs:** Update README to reflect new OpenGeoDB import support.

## 1.8.6 - 2024-10-27

### Fixed

- Fix subtle locking bug in tileutil.

## 1.8.5 - 2024-10-24

### Added

- Implement sorting of tile index database during cleanup.

### Fixed

- Improve error handling during sorting of geographical database by handling more out-of-bounds situations.

## 1.8.4 - 2024-07-16

### Fixed

- Update image database index during cleanup.

## 1.8.3 - 2024-07-15

### Added

- Implement garbage collection mechanism for tile database, invoked using argument `cleanup-tiles`.

### Changed

- **Docs:** Update README.md.
- **Internal:** Prepare `tileutil` for being able to update tiles from server in the future.

## 1.8.2 - 2024-06-21

### Fixed

- Fix deadlock in controller.

## 1.8.1 - 2024-06-20

### Changed

- **Internal:** Remove GOPATH from Makefile and fix typo.

### Fixed

- Fix bugs in the controller.

## 1.8.0 - 2024-06-19

### Added

- Implement a tile database replacing the former file-based tile cache, providing deduplication of image data, metadata storage, and last-update tracking for faster tile lookups.
- Add support for importing and exporting tile data via structured tarballs.

### Changed

- **Docs:** Add documentation about data formats.
- **Docs:** Fix typo in README.md.

## 1.7.1 - 2024-03-03

### Fixed

- Restore JSON as the default import format, reverting an unintended change introduced in v1.7.0.

## 1.7.0 - 2024-02-27

### Added

- Add support for import of CSV location data.

## 1.6.1 - 2024-02-21

### Added

- Remove sorting from the import phase and expose it as a standalone action.

### Changed

- **Internal:** Apply minor code improvements.

## 1.6.0 - 2024-02-20

### Added

- Implement deduplication of GeoDB entries.

### Changed

- **UI:** Apply minor improvements to UI code.

## 1.5.0 - 2024-02-19

### Added

- Implement CSV export of activity data.

## 1.4.1 - 2024-02-15

### Changed

- **UI:** Improve map and tile handling.
- **UI:** Prevent zoom on website.

## 1.4.0 - 2024-02-14

### Added

- Provide option to show map with unaltered colors.

### Changed

- **UI:** Provide map intensities as percentages.
- **UI:** Automatically focus the cursor into the user field when showing the login dialog.
- **UI:** Remove unneeded elements from client-side DOM to save resources.
- **API:** Correct file format names: binary format is now called "OpenGeoDB", and the JSON format is renamed to "Records JSON".
- **Internal:** Move color space conversion from server to client side.

## 1.3.0 - 2024-01-24

### Added

- Add support for GPX import and export alongside existing GeoJSON support.

### Changed

- **UI:** Advance focus from username to password field or initiate login on Enter key at the login screen.
- **UI:** Automatically focus additional UI elements to improve general user experience.
- **API:** Replace the `import-geojson` API call with a more generic `import-geodata` call.
- **Docs:** Update README.md to reflect new GPX support and changes.
- **Internal:** Reorder imports, placing standard library imports first.
- **Internal:** Separate common interfaces into a top-level `geo` package shared by GeoJSON and GPX.
- **Internal:** Generalize `geo/geoutil` to handle both GPX and GeoJSON source data formats.

### Fixed

- Fix precision loss during CSV export/serialization in the geo database package.
- Fix erroneous error messages in the geo database package.

## 1.2.1 - 2022-12-31

### Added

- Implement local data storage in GeoDB file format with import from GeoJSON and export to CSV via the web interface.
- Implement JSON export for location data, structured to allow reimport.

### Changed

- **Docs:** Correct typo in README.md.
- **Internal:** Update to latest version of sydney graphics.

### Fixed

- Fix error causing binary GeoDB exports to be corrupted due to an unupdated offset during download.

## 1.1.0 - 2022-08-28

### Added

- Add facility to store activity data.
- Calculate statistics over activity data.
- Support the new GeoJSON timestamp format (RFC3339) used by Google Location History, replacing the previous milliseconds-since-epoch format.
- Add configuration option to disable TLS on the web server for reverse-proxy deployments.

### Changed

- **API:** Support partial content serving and range requests on the web server.
- **Docs:** Update documentation to reflect the new GeoJSON timestamp format and batched location handling.
- **Internal:** Project and filter locations in batches instead of individually for optimized location handling.
- **Internal:** Replace deprecated `io/ioutil` calls with `io` and `os` package equivalents.
- **Internal:** Make application modules-aware.
- **Internal:** Update to latest version of sydney graphics.

### Fixed

- Prevent leaking file descriptors in the web server.
- Fix index out of bounds exception when handling activity metadata.
- Allow for "sloppy" dates and fix potential infinite loop in metadata handling.
- Make timestamp parsing case-insensitive for greater tolerance.
- Fix error in session handling concerning timed-out sessions.
- Fix a variable name in the tile handler.

## 1.0.0 - 2020-06-22

### Added

- Implement initial OpenStreetMaps integration.
- Add facility to filter data points by time stamp.
- Add support for different color mappings and point spreading.
- Implement user and session management.
- Implement limits on concurrent rendering processes.

### Changed

- **UI:** Optimize performance when using map tiles by fetching individual tiles from server and assembling them with data overlay on the client side.
- **UI:** Display meta-data (coordinates and zoom level) for the current map view.
- **UI:** Turn map intensity into dropdown with further optimizations and controls for map background intensity.
- **Docs:** Update README with more details on how to integrate with map services.
- **Internal:** Exploit much more concurrency to significantly improve visualization performance.
- **Internal:** Update web server binding and disable logging.
- **Internal:** Trim all JavaScript code via `make fmt`.
- **Internal:** Make JavaScript code ECMAScript 2015 compliant (replace `var` with `const`/`let`, improve type safety, remove unused calculations).

### Fixed

- Fix potential race condition in session management.

