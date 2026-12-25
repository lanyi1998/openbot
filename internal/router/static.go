package router

import (
	"io/fs"
	"net/http"

	"project/web"

	"github.com/gin-gonic/gin"
)

func static(r *gin.Engine) {
	if assets, err := fs.Sub(web.Dist, "dist/assets"); err == nil {
		files := http.StripPrefix("/assets/", http.FileServer(http.FS(assets)))
		r.GET("/assets/*filepath", func(c *gin.Context) {
			c.Header("Cache-Control", "public, max-age=31536000, immutable")
			files.ServeHTTP(c.Writer, c.Request)
		})
	}
	if avatars, err := fs.Sub(web.Dist, "dist/avatars"); err == nil {
		files := http.StripPrefix("/avatars/", http.FileServer(http.FS(avatars)))
		r.GET("/avatars/*filepath", func(c *gin.Context) {
			c.Header("Cache-Control", "public, max-age=86400")
			files.ServeHTTP(c.Writer, c.Request)
		})
	}
	if favicon, err := fs.ReadFile(web.Dist, "dist/favicon.ico"); err == nil {
		r.GET("/favicon.ico", func(c *gin.Context) { c.Data(http.StatusOK, "image/x-icon", favicon) })
	}

	spa := func(entry string) gin.HandlerFunc {
		content, _ := fs.ReadFile(web.Dist, entry)
		return func(c *gin.Context) {
			c.Header("Cache-Control", "no-cache")
			c.Data(http.StatusOK, "text/html; charset=utf-8", content)
		}
	}
	chatPage := spa("dist/index.html")
	adminPage := spa("dist/admin/index.html")

	r.GET("/", chatPage)
	r.GET("/llms", chatPage)
	r.GET("/shares", chatPage)
	r.GET("/admin", func(c *gin.Context) { c.Redirect(http.StatusFound, "/admin/") })
	r.GET("/admin/*filepath", adminPage)
}
