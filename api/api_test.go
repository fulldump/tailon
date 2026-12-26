package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/fulldump/apitest"
	"github.com/fulldump/biff"

	"github.com/fulldump/tailon/queue"
)

type JSON = map[string]interface{}

func TestAcceptance(t *testing.T) {

	biff.Alternative("Setup", func(a *biff.A) {

		qs := queue.NewMemoryService()

		// requests go through a fake Glue that turns the project API key
		// into a signed identity, like production
		glue := newFakeGlue(t, qs)
		glue.addAPIKey("my-api-key", "my-project")

		api := apitest.NewWithHandler(glue)

		biff.Alternative("List queues", func(a *biff.A) {
			res := api.Request("GET", "/v1/queues").WithCredentials("my-api-key", "my-api-secret").Do()

			biff.AssertEqualJson(res.BodyJson(), []string{})
		})

		biff.Alternative("Create queue", func(a *biff.A) {
			res := api.Request("POST", "/v1/queues").WithCredentials("my-api-key", "my-api-secret").WithBodyJson(JSON{
				"name": "my-queue",
			}).Do()
			Save(res, "Create queue", ``)

			biff.AssertEqual(res.BodyString(), "")
			biff.AssertEqual(res.StatusCode, http.StatusCreated)

			biff.Alternative("List queues", func(a *biff.A) {
				res := api.Request("GET", "/v1/queues").WithCredentials("my-api-key", "my-api-secret").Do()
				Save(res, "List queues", ``)

				biff.AssertEqualJson(res.BodyJson(), []string{"my-queue"})
			})
			biff.Alternative("Retrieve queue", func(a *biff.A) {
				res := api.Request("GET", "/v1/queues/my-queue").WithCredentials("my-api-key", "my-api-secret").Do()
				Save(res, "Retrieve queue", ``)

				biff.AssertEqual(res.StatusCode, http.StatusOK)
				biff.AssertEqualJson(res.BodyJson(), JSON{
					"name":     "my-queue",
					"len":      0,
					"writes":   0,
					"reads":    0,
					"reserved": 0,
				})
			})
			biff.Alternative("Write messages", func(a *biff.A) {

				body := strings.Join([]string{
					`{"id":1,"message":"element 1"}`,
					`{"id":2,"message":"element 2"}`,
					`{"id":3,"message":"element 3"}`,
				}, "\n")

				res := api.Request("POST", "/v1/queues/my-queue:write").WithCredentials("my-api-key", "my-api-secret").
					WithBodyString(body).Do()
				Save(res, "Write messages", ``)

				biff.AssertEqual(res.StatusCode, http.StatusNoContent)
				biff.AssertEqual(res.BodyString(), "")

				biff.Alternative("Read messages", func(a *biff.A) {
					res := api.Request("GET", "/v1/queues/my-queue:read").WithCredentials("my-api-key", "my-api-secret").
						WithHeader("Limit", "3").Do()
					Save(res, "Read messages", ``)

					dec := json.NewDecoder(strings.NewReader(res.BodyString()))

					for i := 1; i <= 3; i++ {
						m := JSON{}
						dec.Decode(&m)
						biff.AssertEqualJson(m, JSON{"id": i, "message": "element " + strconv.Itoa(i)})
					}
				})
			})

		})

	})

}
