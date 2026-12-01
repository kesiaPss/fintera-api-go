package handlers

import (
	"testing"

	"github.com/gin-gonic/gin"
)

// Guards the portfolio routes: gin must accept the static /users/clients sibling
// next to the /users/:user_id subtree, the way it already does for /users/stats.
func TestRouterAllowsStaticUsersClientsAlongsideParam(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/users/stats", func(c *gin.Context) {})
	r.GET("/users/:user_id", func(c *gin.Context) {})
	r.GET("/users/:user_id/clients", func(c *gin.Context) {})
	r.GET("/users/clients", func(c *gin.Context) {})

	found := 0
	for _, route := range r.Routes() {
		if route.Method == "GET" && route.Path == "/users/clients" {
			found++
		}
	}
	if found != 1 {
		t.Fatalf("registered /users/clients handlers = %d, want 1", found)
	}
}
