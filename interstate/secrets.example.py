"""Copy to secrets.py locally; never commit real credentials."""

WIFI_SSID = "YOUR_2_4_GHZ_WIFI_NAME"
WIFI_PASSWORD = "YOUR_WIFI_PASSWORD"

AUTH_HEADERS = {
    "CF-Access-Client-Id": "YOUR_DEVICE_CLIENT_ID",
    "CF-Access-Client-Secret": "YOUR_DEVICE_CLIENT_SECRET",
}

# For a future backend that validates device bearer tokens instead:
# AUTH_HEADERS = {"Authorization": "Bearer YOUR_DEVICE_TOKEN"}
