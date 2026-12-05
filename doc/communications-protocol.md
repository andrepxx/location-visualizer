# Protocol for communication between location-visualizer and client applications

This document describes the communications protocol that is used between *location-visualizer* and client applications, like the web-based UI client or official CLI client that this project provides. Implementers of third-party applications who want to integrate with *location-visualizer*, for example for uploading location data, can refer to this document.

Note that even though the protocol is documented here, it is not considered an open API, but rather an internal implementation detail of *location-visualizer*, which means that it may change at any time and in non-backward compatible ways.

## Transport protocols and API endpoint

The API endpoint you will talk to is `/cgi-bin/locviz`.

As a sidenote: Please don't pay too much attention to the term *CGI* appearing all over the place. The application technically doesn't make use of CGI anywhere. When it appears inside of messages, the appropriate term would probably be something like *action*.

As long as *location-visualizer* runs with its default configuration, you can only talk to the server via TLS (HTTPS), by default on port 8443. It also has a non-TLS (HTTP) port open, by default port 8080, but all it will do is redirect your client to the TLS part.

There is a configuration option called *TLSDisabled* in `config/config.json`, which I added since some people had very specific use cases, like operating *location-visualizer* behind a reverse proxy. However, it'd **strongly** advise **against** it for general use. The "official" CLI client also communicates exclusively via TLS and does **not** support "plain" HTTP.

Most calls can be done via GET or POST method and with either "application/x-www-form-urlencoded" or "multipart/form-data" encoding, but the convention is (and the "official" client does it this way) to always use POST, use "multipart/form-data" when submitting files (no other choice) and use "application/x-www-form-urlencoded" otherwise.

## Password-based authentication protocol

*location-visualizer* is designed to use **strong, challenge-response based authentication** and a client will have to get past this authentication before it is authorized to access any data. The password-based variant of this authentication scheme is described here.

(**Note:** A token-based authentication method for use by third-party applications is also available for submission of coordinate data. Please see the section below for more details.)

**1. Send an authentication request to the server**

Request: `cgi=auth-request&name=[your username]`

The response will be an "application/json", which looks like this:

```json
{
	"Success": true,
	"Reason": "",
	"Nonce": "[64 bytes of Base64 encoded stuff]",
	"Salt": "[64 bytes of Base64 encoded stuff]"
}
```

The reason will be different from "" if `Success == false` and will contain a natural-language explanation of what went wrong.

Server-side implementation detail: When multiple clients perform an `auth-request` for the same user, they will (usually) all obtain the same challenge. This prevents a denial-of-service scenario. If they were to obtain distinct challenges, then one of the following would have to be true.

- Either the server would have to retain **all** challenges it ever handed out in order to accept a solution for **any** of them from a legitimate client, which would require unbounded storage.
- Or the server would only accept the solution to the **most recent** challenge (or a limited set of the most recent N challenges), in which a "rogue client" could prevent a legitimate one from establishing a session by rapidly requesting more challenges.

Instead, the server (atomically) chooses a new random challenge after the current one has been solved and a session established. This maintains the property that a solution can (with overwhelming probability) only be used once to obtain a valid session, while avoiding the DoS scenarios. It creates a subtle window for races between legitimate clients, which should be acceptable.

**2. Calculate the authentication response**

If your user entered a password, the authentication response will be H(nonce . H(salt . H(password))), where H is the SHA-512 function and "." is concatenation of the byte streams.

Note that the nonce and salt come from the server Base64 encoded, but you will have to decode them and obtain the raw bytes before doing the above calculation / hashing. Calculate the resulting hash and Base64 encode it before sending it back to the server in an authentication response.

Note that the design does not make use of "key stretching" through repeated iterations of a cryptographic function. This deliberately avoids consuming server resources on invalid authentication attempts.

**3. Send the authentication response to the server**

Request: `cgi=auth-response&name=[your username]&hash=[the authentication response]`

The response will be an "application/json", which looks like this:

```json
{
	"Success": true,
	"Reason": "",
	"Token": "[64 bytes of Base64 encoded stuff]"
}
```

This token is what you will need for authorization. You can just save it as a string, or you can Base64-decode it and save the binary data it represents and re-encode it on demand. (The official client does the latter, which is a bit more "strict" / "validating".)

**4. Perform whatever actions you need to perform**

For example, import / upload or export / download coordinate data, activity data, etc.

**5. Terminate the session**

Finally, after the upload, you should terminate the session again.

Request: `cgi=auth-logout&token=[the session token]`

Hopefully, this will return the following.

```json
{
	"Success": true,
	"Reason": ""
}
```

After this, the session token will be invalid and will no longer be accepted by the server.

Server-side implementation-detail: Sessions can also expire by inactivity or through server restarts. Session expiry by inactivity can be configured in `config/config.json`. The default timeout is two hours. Presenting a well-formed request including a valid session token to the server refreshes the session and resets the expiry timer.

## Public-key cryptography authentication protocol

As an alternative to the password-based authentication protocol, clients can also perform public-key cryptography authentication based on RSA PSS (Probabilistic Signature Scheme). The procedure is similar to the password-based challenge-response method outlined above, only step 2 and step 3 differ slightly.

**Step 2: Calculate the authentication response**

The authentication response will be `SignPSS(nonce, pk)`, using SHA-512 as the hash function, with `pk` being the RSA private key.

**Step 3: Send the authentication response to the server**

Request: `cgi=auth-response-public-key&name=[your username]&signature=[the authentication response]`

The response will be the same as in case of the password-based authentication.

## Uploading coordinate data

You can use an authenticated session to upload coordinate data to the server.

To do so, you currently **have** to use "multipart/form-data" encoding.

You have to encode the following fields.

```
"token": [the session token]
"cgi": "import-geodata"
"format": [one of "opengeodb", "csv", "gpx" or "json"]
"strategy": [one of "all", "newer" or "none"]
"file": [the data, in the specified format, as a file upload per the MIME specification]
```

If you only want to post a single location, then CSV might be a good choice for that format, since it doesn't contain any headers / trailers, so you may just submit a single line or an arbitrary number of lines.

The server will respond with a rather large and complex, JSON-based "import report", in which it tries to explain how it merged the data you submitted into its current dataset. If you don't care about the details, just ignore it - except perhaps the boolean indicating whether the import was successful at all.

## Alternative submission of coordinate data for third-party applications

For third-party clients or endpoints, which do not implement the full challenge-response based authentication and application protocol, there is a special "CGI" (action) called `submit-coordinates`, which allows authentication by device tokens. Such endpoints are typically IoT devices or other embedded systems like sensors deployed in the field, but also third-party mobile applications or message brokers.

Device tokens are static secrets of (currently) 64 bit size, which are sent along a request from an endpoint. You can think of a device token as a "static" session token for a session, which does not expire (unless the device token is explicitly revoked). Device tokens are stored and displayed and transmitted to the server in hexadecimal encoding.

Device tokens are bound to the users, for which they are generated. Each user can have an arbitrary number of device tokens attached. *location-visualizer* stores metadata for each device token, such as its creation time and a textual description, which allows for identification of the device the token was issued for. Device tokens can be individually revoked (removed from the user account) in case they get compromised.

A size of 64 bits is considered insufficient for cryptographic keys. However, device tokens only serve as a means of authenticating the submitting device or sensor to the data recipient. A rogue client submitting requests to an instance of *location-visualizer* every 5 milliseconds would need, on average, 1.5 billion years, to randomly guess a 64 bit token and successfully submit a fake measurement.

To submit data to *location-visualizer* via a device token, send the following request to the API endpoint.

Request: `cgi=submit-coordinates&name=[your username]&devicetoken=[the device token]&time=[timestamp]&latitude=[latitude]&longitude=[longitude]`

Provide the name of the user which provisioned the device token. Data submitted by the sensor will be considered as being uploaded by the respective user, which means that this user must have the `geodb-write` permission for the submission to succeed.

The device token must be transmitted in hexadecimal encoding.

The timestamp must be in the format described by *RFC 3339* and has millisecond precision.

Latitude and longitude values must be in decimal representation, using '.' as the decimal separator. Latitudes on the northern hemisphere (north of the equator) are considered "positive", while latitudes on the southern hemisphere (south of the equator) are considered "negative". Longitudes east of the zero meridian are considered "positive", while longitudes west of the zero meridian are considered "negative". Negative values are prefixed by unary minus (`-`), while positive values have no prefix. A zero latitude or longitude is, by convention, considered "positive".

Latitudes and longitudes are stored with a resolution of $ 10^{-7} $ degrees. Values with less than seven digits after the decimal separator are filled up with zeros after their last digit. Values with more than seven digits after the decimal separator are truncated (**not** rounded) to a precision of seven digits after the decimal separator. To achieve optimal precision when submitting data to *location-visualizer*, consider rounding sensor data and storing the result in a fixed-point representation on your sensor platform.
