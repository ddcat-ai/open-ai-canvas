package handler

import (
	"encoding/xml"
	"net/http"
	"net/url"
	"strings"

	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

type sitemapDocument struct {
	XMLName xml.Name     `xml:"urlset"`
	XMLNS   string       `xml:"xmlns,attr"`
	URLs    []sitemapURL `xml:"url"`
}

type sitemapURL struct {
	Loc string `xml:"loc"`
}

// RegisterSiteMetadataRoutes exposes crawler metadata outside the JSON API envelope.
func RegisterSiteMetadataRoutes(r *gin.Engine, svc *service.Service) {
	r.GET("/robots.txt", func(c *gin.Context) {
		origin := requestOrigin(c)
		c.Data(http.StatusOK, "text/plain; charset=utf-8", []byte(buildRobots(origin)))
	})
	r.GET("/sitemap.xml", func(c *gin.Context) {
		features, err := svc.FeatureAvailability()
		if err != nil {
			failService(c, err)
			return
		}
		paths := []string{"/", "/create", "/login", "/register"}
		if features.WelcomeEnabled {
			paths = append(paths, "/welcome")
		}
		body, err := buildSitemap(requestOrigin(c), paths)
		if err != nil {
			failInternal(c, http.StatusInternalServerError, err)
			return
		}
		c.Header("Cache-Control", "public, max-age=600")
		c.Data(http.StatusOK, "application/xml; charset=utf-8", body)
	})
}

func requestOrigin(c *gin.Context) string {
	scheme := strings.TrimSpace(strings.Split(c.GetHeader("X-Forwarded-Proto"), ",")[0])
	if scheme != "http" && scheme != "https" {
		if c.Request.TLS != nil {
			scheme = "https"
		} else {
			scheme = "http"
		}
	}
	host := strings.TrimSpace(c.Request.Host)
	host = strings.ReplaceAll(strings.ReplaceAll(host, "\r", ""), "\n", "")
	if host == "" {
		return ""
	}
	return (&url.URL{Scheme: scheme, Host: host}).String()
}

func buildRobots(origin string) string {
	var builder strings.Builder
	builder.WriteString("User-agent: *\nAllow: /\n")
	for _, path := range []string{"/api/", "/admin", "/assets", "/canvas", "/projects", "/teams", "/tasks", "/settings", "/plugins", "/skills", "/wallet", "/referral"} {
		builder.WriteString("Disallow: ")
		builder.WriteString(path)
		builder.WriteByte('\n')
	}
	if origin != "" {
		builder.WriteString("Sitemap: ")
		builder.WriteString(origin)
		builder.WriteString("/sitemap.xml\n")
	}
	return builder.String()
}

func buildSitemap(origin string, paths []string) ([]byte, error) {
	document := sitemapDocument{XMLNS: "http://www.sitemaps.org/schemas/sitemap/0.9"}
	for _, path := range paths {
		document.URLs = append(document.URLs, sitemapURL{Loc: origin + path})
	}
	body, err := xml.MarshalIndent(document, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), body...), nil
}
