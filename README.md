# curl_proxy

## Description

`curl_proxy` is a curl-compatible CLI that routes HTTP requests through an AWS API Gateway in one region. Because the request is forwarded by the gateway, the target server sees the gateway's IP addresses instead of your own.

## Installation

```
go install -v github.com/r9Mody/curl_proxy/cmd/curl_proxy@latest
```

## Configuration

Configuration lives at `~/.config/curl_proxy/config.yaml`:

```yaml
aws:
  access_key_id: ""
  secret_access_key: ""
  region: us-east-1
```

The first run creates this template and exits so you can fill it in. The keys need permissions for API Gateway (to create and invoke REST APIs) and STS (to validate the credentials). Keep the file private with `chmod 600 ~/.config/curl_proxy/config.yaml`, and never commit it.

## Usage

```
# GET request
curl_proxy https://example.com/

# POST with data and a custom header
curl_proxy -X POST -H "Content-Type: application/json" -d '{"name":"test"}' https://example.com/api

# Save the response body to a file
curl_proxy -o page.html https://example.com/
```
