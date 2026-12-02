# Device trust anchor

`root.der` contains the public **GTS Root R4** trust anchor for
`wss://picture-it.michaellutz.org/ws`. Never store a private key in this
directory or on the device.

- Source: the development machine's system-trusted CA store (Arch Linux).
- Issuer documentation: https://pki.goog/repository/
- Certificate validity: June 22, 2016 through June 22, 2036 (UTC).
- DER size: 525 bytes.
- SHA-256: `349dfa4058c5e263123b398ae795573c4e1313c83fe68f93556cd5e8031b3c7d`.
- Checked December 1, 2026: the endpoint's hostname and certificate chain validate
  on the host using **only this root**, including over TLS 1.2. The observed
  chain uses the Google Trust Services WE1 intermediate. Live device validation
  still needs Wi-Fi provisioning and a separate test.

## Replacing the trust anchor

Obtain the root from the CA's official distribution or another authenticated,
trusted source. Verify the root's identity/fingerprint and the server's chain
on your computer. Do not blindly trust a certificate downloaded from an
unverified connection to the server you are trying to authenticate.

Convert a trusted PEM root to the single-certificate DER format supported by
the board's MicroPython/mbedTLS implementation:

```sh
openssl x509 -in /path/to/trusted-root.pem -outform DER -out interstate/certs/root.der
openssl x509 -inform DER -in interstate/certs/root.der -noout -subject -issuer -dates -fingerprint -sha256
```

The root, unlike a private key or an Access token, is public and may be committed.
Update its source and SHA-256 fingerprint here when replacing it. The client
loads only this explicit trust anchor, requires a valid chain, and checks the
configured hostname using `server_hostname`. There is no insecure fallback.

Recheck trust when changing hosting/issuers or before root expiration. Normal
leaf certificate renewal under the same trusted root should not require a
device change. This initial client loads one DER root; adding a multi-root
bundle requires checking firmware support rather than concatenating DER files.
