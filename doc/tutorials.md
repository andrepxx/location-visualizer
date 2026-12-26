# Tutorials

These tutorials will guide you through the process of setting up and operating *location-visualizer*. They will start with the basics, like building the application, configuring an initial user and configuring a map service, and then cover more advanced topics, like integrating IoT devices, *systemd* integration, remote administration and public-key authentication.

## Introduction

*location-visualizer* is a lightweight high-performance Geographic Information System (GIS) for collecting, managing, processing, and visualizing location and activity data. It can run for a single user on a usual notebook or desktop computer or scale to enterprise-grade infrastructure.

It imports and exports OpenGeoDB, CSV (RFC 4180), GPX, and Google Records JSON, stores activity data, and supports *OpenStreetMap* integration and live sensor streaming via device tokens.

It integrates with *systemd* and provides a web interface alongside a CLI client. Security features include multi-user support, fine-grained permissions, salted password hashes, challenge-response authentication (password-based or public-key authentication using RSA-PSS), and TLS 1.3 transport encryption featuring ECDH over Curve25519, and either a combination of ChaCha20 and Poly1305 or AES-GCM for authenticated encryption.

## Installation and initial setup

1. Build the application and create TLS keys

Setting up *location-visualizer* involves building the `locviz` binary from source, generating TLS keys, creating a user account with specific permissions, and launching the web server.

```bash
cd ~/go/src/
go get -d github.com/andrepxx/location-visualizer
cd github.com/andrepxx/location-visualizer/
make keys
make
```

Running `make keys` generates server keys for encrypting traffic between the frontend and backend, while make builds the binary. For production, you can either swap in your own TLS keys or configure a reverse proxy.

2. Create a user and set credentials

Before launching the server, you must create at least one account using the CLI. Run the following commands with your chosen user name (in this example `username`) and password (in this example `secret`).

```bash
./locviz create-user username
./locviz set-password username secret
```

3. Assign Permissions

New accounts start with zero privileges, so you need to grant specific roles via `./locviz add-permission [user] [permission]`.

Core permissions to display the map and data overlays:

```bash
./locviz add-permission username get-tile
./locviz add-permission username render
./locviz add-permission username get-live-position
```

Read access for location and activity data:

```bash
./locviz add-permission username activity-read
./locviz add-permission username geodb-read
./locviz add-permission username geodb-download
```

(The permission `geodb-download` controls export of the full location data, which may be sensitive.)

Write access for location and activity data:

```bash
./locviz add-permission username activity-write
./locviz add-permission username geodb-write
```

Optionally, to allow for clearing the database:

```bash
./locviz add-permission username geodb-clear
```

(This is a destructive operation.)

If you want to be able to create or remove users, as well as change permissions and credentials (passwords and keys) on the fly, you need to have (at least) one user with the `admin` permission.

```bash
./locviz add-permission username admin
```

4. Start the server

Once your account and permissions are configured, start the service:

```bash
./locviz
```

When the console confirms the web interface is ready, open https://localhost:8443/ in your browser and sign in with your new credentials. If you used the self-signed keys from `make keys`, your browser will display a certificate warning that you will need to accept.

## Configuring a map service

To enable *OpenStreetMap* (or another map service) in *location-visualizer*, open `config/config.json` in your installation directory, set `"UseMap": true,` and configure the tile server URL using the ${z}, ${x}, and ${y} coordinate placeholders (e. g. `"MapServer": "https://example.com/${z}/${x}/${y}.png",`).

**Important:**

- When map integration is first enabled, the UI may feel slow or temporarily unresponsive while *location-visualizer* downloads tiles and stores them in its local cache. Performance stabilizes once frequently viewed regions are cached.
- If you point *location-visualizer* to a public tile server, review and follow the provider's usage policy (such as rate limits and cache eviction policy), or consider pointing it to a local or paid tile server for heavy usage.

## Pre-fetching map data

You can prefetch map tiles, though this is no longer recommended for standard usage. To prefetch tiles, run the following command while the service is **stopped** (to avoid concurrent writes to the map cache).

```bash
./locviz -prefetch 7
```

If you want to pre-fetch tiles, it is recommended that you pre-fetch up to a maximum zoom level of 7 or 8. If you want to pre-fetch tiles to a higher zoom level, you will have to additionally add the `-hard` flag. This acts as a safeguard confirming that you understand the download will take a long time, place heavy load on the tile provider, and consume massive amounts of disk space (potentially exhausting your storage).

**Why prefetch is discouraged:**

- **Improved caching:** Prefetch was mainly needed in older versions before tile handling was optimized. Modern versions efficiently fetch and cache tiles on demand as you view map regions.
- **Infrastructure load and storage requirements:** Bulk-downloading global map dataq puts unnecessary strain on public tile servers and fills up your local tile database with regions you may never view.

## Managing map data

You may want to modify your tile cache, for example to back it up, move it to a different system, or to manually expire broken or outdated tiles. Always perform these operations with the server **stopped**.

- Export: `./locviz export-tiles [tile-archive.tar.gz]`
- Extract the archive into a temporary working directory, remove unwanted files, then recompress the working directory into a Gzip-compressed tarball.
- Remove your existing cache files: `rm data/tile.bin data/tile.idx`
- Import: `./locviz import-tiles [tile-archive.tar.gz]`

General cleanup:

- Run `./locviz cleanup-tiles` to reclaim disk space occupied by outdated or unreferenced map tiles.

## Importing location data

You can import location data - including the OpenGeoDB wire format, GPS Exchange (GPX), CSV (RFC 4180), and Records JSON - either by drag and drop via the web interface or by using the command-line (CLI) client.

1. Import via the web interface

- Sign in to the web UI with an account that has both `geodb-read` and `geodb-write` permissions.
- Open the sidebar and click the *GeoDB* button.
- Select your data format and import strategy from the dropdown.
- Drag and drop your `.geodb`, `.csv`, `.gpx` or `.json` file from your file explorer into the browser window.
- An import report will display once the import is finished.

**Important:** Submit the data one file at a time and wait for each import to finish before submitting the next file. After each file, you will have to select the data format and import strategy again.

2. Import via the CLI client

For automated scripts or large datasets, use the import-geodata command against a running server:

`./locviz remote import-geodata [host] [port] [certificate_file_path] [name] [password] [format] [strategy] [input_file_path]`

To use public-key authentication, replace the command `import-geodata` with `import-geodata-pk` and replace `[password]` with a path to the RSA (private) key file.

Supported formats: `opengeodb`, `csv`, `gpx` or `json`

Import strategies: `all`, `newer` or `none`

## Exporting or backing up location and activity data

To backup or export your location and activity data, you can either use the web interface to export standard formats or use the CLI for automated backups or data ingestion into external tools (e. g. for deeper statistical analysis).

1. Export via the web interface

For a quick manual export if your location and activity data:

- Sign in to the web UI with an account that has both `geodb-read` and `geodb-download` permissions.
- Open the sidebar and click the *GeoDB* button.
- Click on the download link for your desired export format (OpenGeoDB, CSV, Compact GPX, Pretty-printed GPX, Compact Records JSON, Pretty-printed Records JSON) to download an export of your coordinate data.
- Wait until the download finishes.
- Click *Back* and click the *Activities* button.
- Scroll to the bottom and click on the CSV download link to download an export of your activity data.

2. Export via the CLI client

**Export location data:**

```bash
export-geodata host port certificate_file_path name password format output_file_path
```

An equivalent `export-geodata-pk` command exists, which takes the path to an RSA private key file instead of a password.

Supported formats: `opengeodb`, `csv`, `gpx`, `gpx-pretty`, `json`, `json-pretty`

For human editing, prefer `gpx-pretty` over `gpx` and `json-pretty` over `json`. These include line breaks, whitespace and indentation. The `gpx` and `json` formats save some storage by omitting unnecessary whitespace characters, but are primarily for machine consumption. For example, many text editors will break or perform poorly with all data squashed into a single long line.

**Export activity data:**

```bash
export-activity-csv host port certificate_file_path name password output_file_path
```

Activity exports are always in CSV format, so no format parameter exists.

## systemd integration and security hardening

To run location-visualizer as a hardened background service, create the unit file in `/etc/systemd/system/locviz.service` using the provided template, then enable and start the service using `systemd`.

```
[Unit]
Description = location-visualizer Server
After = network-online.target
Wants = network-online.target

[Service]
Type = simple
User = <<<CHOSEN USER>>>
Group = <<<CHOSEN GROUP>>>
WorkingDirectory = <<<PATH TO LOCATION VISUALIZER INSTALLATION>>>
ExecStart = <<<PATH TO LOCVIZ EXECUTABLE>>>
Restart = always
RestartSec = 5

# --- Hardening ---
NoNewPrivileges = true
CapabilityBoundingSet =
RestrictSUIDSGID = true
MemoryDenyWriteExecute = true
RestrictAddressFamilies = AF_INET AF_INET6 AF_UNIX
RemoveIPC = true
SystemCallFilter = @system-service
SystemCallArchitectures = native
RestrictNamespaces = true

# --- File system and kernel sandboxing ---
ProtectSystem = strict
ProtectProc = invisible
ProcSubset = pid
ProtectHome = read-only
ReadWritePaths = <<<PATH TO "data/" DIRECTORY>>>
PrivateTmp = true
PrivateDevices = true
ProtectClock = true
ProtectKernelLogs = true
ProtectKernelModules = true
ProtectKernelTunables = true
ProtectControlGroups = true
ProtectHostname = true

[Install]
WantedBy = multi-user.target
```

Load the configuration.

```bash
systemctl daemon-reload
```

Start the service.

```bash
systemctl start locviz.service
```

And configure it to start at boot.

```bash
systemctl enable locviz.service
```

Further commands:

- To start the service: `systemctl start locviz.service`
- To restart the service: `systemctl restart locviz.service`
- To stop the service: `systemctl stop locviz.service`
- To enable start at boot: `systemctl enable locviz.service`
- To disable start at boot: `systemctl disable locviz.service`
- To check its status: `systemctl status locviz.service`
- To view logs: `journalctl -u locviz.service`

## Configure mobile GNSS loggers or IoT devices / sensors

To stream live coordinates from a mobile phone or IoT device, you have to run an instance of *location-visualizer* on a publicly accessible server.

Generate a device token for a user with `geodb-write` permission and configure your logging app to send data to *location-visualizer*.

1. Provision a device token

First, ensure the target user has the `geodb-write` permission. The device inherits write access from the account it is attached to.

Then, provision a device token.

```bash
./locviz create-device-token [username] "Description for the device"
```

This will output a hexadecimal device token that you will need to configure your mobile app or IoT device / sensor.

2. Configure the device or sensor

Configuration of the device or sensor is specific to the hardware or software you use. Some devices may support direct integration with *location-visualizer*, while others will support generic GNSS or network protocols, many of which are also supported by *location-visualizer*. Yet others may require specialized glue code or IoT gateways for interoperation. We cannot cover all possible configurations here, but we will cover the general process on the example of *mendhak/gps-logger*, also known as *GPS Logger for Android*.

Open **Logging details** --> **Log to custom URL**, then enter the following settings:

- URL: `https://[hostname]:[port]/cgi-bin/locviz`
- HTTP Body: `cgi=submit-coordinates&name=[your username]&devicetoken=[the device token]&time=%TIME&latitude=%LAT&longitude=%LON`
- HTTP Headers: `Content-Type: application/x-www-form-urlencoded`
- HTTP Method: `POST`

Replace all the placeholders in square brackets with the actual values for the host name, port, user account and device token.

Any client capable of sending HTTPS POST (or GET) requests can use the same API endpoint to submit coordinates.

You will usually need to import / trust your server's certificate in GPSLogger's SSL validation settings so requests are not rejected.

**Revoking access:** If a sensor or phone is lost, compromised or gets decommissioned, you can revoke its token from the associated user account without changing your main user credentials.

## Viewing live sensor data on the map

To view real-time sensor position on the map, grant the `get-live-position` permission to your viewing account and enable live tracking in the web UI sidebar while a device or browser streams coordinates to the server.

1. Grant the required permissions

Ensure the account you use to view the map has the `get-live-position` permission along with the standard map-viewing permissions (`get-tile` and `render`).

```bash
./locviz add-permission [username] get-live-position
```

2. Enable live view in the web UI

- Log into the web interface with your authorized account.
- Open the sidebar and look for the `Live` controls.
- Toggle live position on so the frontend subscribes to live position updates broadcast from the backend and renders the current marker (alongside recorded data points) on the map.

**Data flows:**

When a mobile logger or sensor pushes updates to the server (either directly or via an IoT gateway), *location-visualizer* records the point in the location database and updates the live position.

Since `get-live-position` is separate from `geodb-read` and `geodb-write`, you can create a restricted "viewer" account with only `get-tile`, `render`, and `get-live-position` so family members or dispatchers can watch real-time movement without accessing or modifying your historical location records.

## Configuring activity tracking

To track physical activities, such as step counts, distances travelled, body weight, and energy expenditure, in *location-visualizer*, you need to grant `activity-read` and `activity-write` permissions to your user account and log entries through the *Activity* section of the web interface.

1. Grant activity logging permissions

Before viewing or logging activity metrics, ensure your user account has both read and write roles for the activity database.

```bash
./locviz add-permission [username] activity-read
./locviz add-permission [username] activity-write
```

2. Record activity metrics via the web interface

- Log into the web interface with your authorized account.
- Open the sidebar and click on the `Activities` button.
- Scroll to the very bottom, then click on the `Add` button to add a new entry.
- Enter your metrics into the popup dialog and click `Add` to add the record (or `Cancel` to discard it).

You can also edit and remove individual entries using the links to the right of the respective lines.

When you click on the time stamp in the leftmost column, your geo data will be filtered down to the section in time associated with the actitivity group you selected, allowing you to correlate your GNSS tracks with activity data.

You can also bulk-import activity data (for example from a spreadsheet application or another fitness tracking application using the same data format) using the `Import` button on the very bottom of the `Activities` view.

3. Exporting and backing up activity data

You can export your recorded activity log to a standard CSV file for spreadsheets or external analysis either by clicking the download link at the bottom of the `Activities` view, or through the CLI client.

```bash
./locviz remote export-activity-csv [host] [port] [certificate_file_path] [username] [password] [output_file_path]
```

Alternatively, you can use the `export-activity-csv` remote command, replacing `[password]` with a path to an RSA key file for authentication.

## Data cleansing operations - sorting coordinates and removing duplicate points in the geographical database

To cleanse your geographical data in *location-visualizer*, open the `GeoDB` panel in the web interface with an account that has both `geodb-read` and `geodb-write` permissions, then run the built-in sorting and duplicate-removal operations.

1. Required permissions

Modifying or organizing records in the geographical database requires your user account to have both read and write permissions on the geographical database.

```bash
./locviz add-permission [username] geodb-read
./locviz add-permission [username] geodb-write
```

2. Running a cleansing operation from the web UI

- **Backup first (recommended):** Before modifying records in place, either download a copy of your database via the `GeoDB` menu, perform an export via the CLI client or back up `data/locations.geodb` directly on your server (with the process stopped), so you can restore it later if needed.
- Log into the web interface, expand the sidebar and click `GeoDB`.
- Select either `sort entries` or `deduplicate entries` from the *Action* menu, then click `Run action`.
- A report will be displayed after the operation finished.

## Managing users and permissions remotely without stopping the service

To manage users, permissions, keys, and device tokens over the network without logging into the server shell, stopping the service, performing the modifications and restarting the service again, grant the `admin` permission to an administrative account.

```bash
./locviz add-permission [username] admin
```

All "routine" administrative capabilities can be performed on a running instance of *location-visualizer*.

**General user management:**

- Creating and removing user accounts: `admin-create-user` / `admin-remove-user`
- Listing users: `admin-list-users`

**Permissions management:**

- Granting and revoking permissions: `admin-add-permission` / `admin-remove-permission`
- Checking permissions: `admin-list-permissions` / `admin-has-permission`

**Password management:**

- Setting and removing passwords: `admin-set-password` / `admin-remove-password`

**Public key management:**

- Setting and removing public keys: `admin-add-public-key` / `admin-remove-public-key`
- Listing and exporting public keys: `admin-list-public-keys` / `admin-show-public-key`

**Device management:**

- Issuing and revoking device tokens: `admin-create-device-token` / `admin-remove-device-token`
- Listing device tokens: `admin-list-device-tokens`

Check the project README for the available `admin` commands and their parameters. All `admin` commands are also available in a `-pk`-suffixed version using public-key authentication. It is recommended that administrative accounts use public-key authentication.

Especially in enterprise deployments, they should have their password-based credentials removed (via `remove-password`) and the "normal" user account of an administrator (if applicable) should be separate from the actual administrative account. The "normal" account will need to have a password set to be able to use the web interface, while the administrative account only has a public key set for authentication.

## Generating RSA key pairs for client authentication with OpenSSL

To set up public-key authentication in *location-visualizer*, generate an RSA key pair with OpenSSL and attach the public PEM file to your user account via add-public-key. The recommended key strength is 4096 bits.

1. Generate the RSA key pair

```bash
openssl genrsa -out client-private.pem 4096
openssl rsa -in client-private.pem -pubout -out client-public.pem
```

The private key (`client-private.pem`) stays on your client machine and is used by the CLI client for authentication.

The public key (`client-public.pem`) must be registered on the server.

2. Restrict file system permissions

Lock down file permissions on the client key file (`client-private.pem`) so only your local user can access it.

```bash
chmod 400 client-private.pem
```

3. Register the public key on the server

Attach the public key (`client-public.pem`) to your user account using either the local CLI on the server (with the service stopped) or remotely via an existing admin account (with the service running).

- Locally on the server (offline):

```bash
./locviz add-public-key [username] "Description for the key" client-public.pem
```

(You will have to upload the file to the server before.)

- Remotely using an `admin` account (online):

```bash
./locviz remote admin-add-public-key [host] [port] [certificate_file_path] [username_of_admin_user] [admin_key_file_path] [username_of_target_user] "Description for the key" client-public.pem
```

4. Optional: Disable password-based authentication for the account

- Locally on the server (offline):

```bash
./locviz remove-password [username]
```

(You will have to upload the file to the server before.)

- Remotely using an `admin` account (online):

```bash
./locviz remote admin-remove-password [host] [port] [certificate_file_path] [username_of_admin_user] [admin_key_file_path] [username_of_target_user] "Description for the key" client-public.pem
```

5. Use `-pk`-suffixes remote commands

Once the public key is registered on the server, you can run any `-pk` command (such as `import-geodata-pk`, `export-geodata-pk`, `export-activity-csv-pk`, or `admin-...-pk`) by supplying the path to `client-private.pem` instead of a password.

```bash
./locviz remote admin list-users-pk <host> <port> <server_cert.pem> <username> client-private.pem
```
