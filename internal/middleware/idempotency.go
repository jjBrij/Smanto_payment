package middleware

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

type IdemStore struct {
	RDB *redis.Client
	TTL time.Duration
}

func NewIdemStore(rdb *redis.Client) *IdemStore {
	return &IdemStore{RDB: rdb, TTL: 24 * time.Hour}
}

func (s *IdemStore) Handler(scope string) gin.HandlerFunc {
	return func(c *gin.Context) {
		key := c.GetHeader("Idempotency-Key")
		if key == "" {
			c.AbortWithStatusJSON(http.StatusBadRequest,
				gin.H{"error": gin.H{"code": "missing_idempotency_key"}})
			return
		}
		body, _ := io.ReadAll(c.Request.Body)
		c.Request.Body = io.NopCloser(bytes.NewReader(body))

		sum := sha256.Sum256(append([]byte(scope+":"), body...))
		reqHash := hex.EncodeToString(sum[:])
		rkey := "idem:" + scope + ":" + key

		ok, err := s.RDB.SetNX(c, rkey+":lock", reqHash, 30*time.Second).Result()
		if err != nil {
			c.AbortWithStatusJSON(http.StatusInternalServerError,
				gin.H{"error": gin.H{"code": "idem_store_error"}})
			return
		}
		if !ok {
			storedHash, _ := s.RDB.Get(c, rkey+":hash").Result()
			if storedHash != "" && storedHash != reqHash {
				c.AbortWithStatusJSON(http.StatusConflict,
					gin.H{"error": gin.H{"code": "idempotency_key_reused"}})
				return
			}
			respJSON, _ := s.RDB.Get(c, rkey+":resp").Result()
			if respJSON == "" {
				c.AbortWithStatusJSON(http.StatusUnprocessableEntity,
					gin.H{"error": gin.H{"code": "request_in_progress"}})
				return
			}
			var resp struct {
				Status int             `json:"status"`
				Body   json.RawMessage `json:"body"`
			}
			_ = json.Unmarshal([]byte(respJSON), &resp)
			c.Data(resp.Status, "application/json", resp.Body)
			c.Abort()
			return
		}
		_ = s.RDB.Set(c, rkey+":hash", reqHash, s.TTL)

		rw := &respRecorder{ResponseWriter: c.Writer, buf: &bytes.Buffer{}}
		c.Writer = rw
		c.Next()

		store := map[string]any{"status": rw.status, "body": json.RawMessage(rw.buf.Bytes())}
		b, _ := json.Marshal(store)
		_ = s.RDB.Set(c, rkey+":resp", b, s.TTL)
		_ = s.RDB.Del(c, rkey+":lock")
	}
}

type respRecorder struct {
	gin.ResponseWriter
	buf    *bytes.Buffer
	status int
}

func (r *respRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}
func (r *respRecorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = 200
	}
	r.buf.Write(b)
	return r.ResponseWriter.Write(b)
}
