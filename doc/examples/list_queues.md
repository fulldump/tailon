# List queues

Curl example:

```sh
curl "https://example.com/v1/queues" \
-H "Api-Key: my-api-key" \
-H "Api-Secret: my-api-secret"
```


HTTP request/response example:

```http
GET /v1/queues HTTP/1.1
Host: example.com
Api-Key: my-api-key
Api-Secret: my-api-secret



HTTP/1.1 200 OK
Content-Length: 13
Content-Type: application/json
Date: Mon, 15 Aug 2022 02:08:13 GMT

[
    "my-queue"
]
```


