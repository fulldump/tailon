# Retrieve queue

Curl example:

```sh
curl "https://example.com/v1/queues/my-queue" \
-H "Api-Key: my-api-key" \
-H "Api-Secret: my-api-secret"
```


HTTP request/response example:

```http
GET /v1/queues/my-queue HTTP/1.1
Host: example.com
Api-Key: my-api-key
Api-Secret: my-api-secret



HTTP/1.1 200 OK
Content-Length: 62
Content-Type: application/json
Date: Mon, 15 Aug 2022 02:08:13 GMT

{
    "len": 0,
    "name": "my-queue",
    "reads": 0,
    "reserved": 0,
    "writes": 0
}
```


