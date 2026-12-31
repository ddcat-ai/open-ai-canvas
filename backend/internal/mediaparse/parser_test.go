package mediaparse

import (
	"encoding/json"
	"testing"
)

func TestMediaParseCatalog(t *testing.T) {
	if len(Catalog) != 50 {
		t.Fatal(len(Catalog))
	}
	seen := map[string]bool{}
	for _, p := range Catalog {
		if seen[p.ID] || len(p.Kinds) == 0 || len(p.Domains) == 0 {
			t.Fatal(p)
		}
		seen[p.ID] = true
		for _, host := range p.Domains {
			q, link, err := Extract("复制分享 https://" + host + "/x?a=1&b=2。")
			if err != nil || q.ID != p.ID || link != "https://"+host+"/x?a=1&b=2" {
				t.Fatal(host, err)
			}
		}
	}
	for _, raw := range []string{"http://127.0.0.1", "https://douyin.com.fake.org/", "https://user@douyin.com/", "https://douyin.com:3000", "https://b23.tv/a https://v.douyin.com/b", "bad"} {
		if _, _, err := Extract(raw); err == nil {
			t.Fatal(raw)
		}
	}
	for _, raw := range []string{"data:123", "javascript:bad", "https://user@media.org", "https://127.0.0.1/a", "https://2130706433", "https://host.local/a", "http://[::1]/"} {
		if SafeURL(raw) {
			t.Fatal(raw)
		}
	}
}
func TestMediaParseFormats(t *testing.T) {
	var response Response
	err := json.Unmarshal([]byte(`{"retcode":200,"succ":true,"data":{"platform":"抖音","video_url":"https://cdn.test/v","video_list":["https://cdn.test/v","https://cdn.test/v2"],"image_list":["https://cdn.test/img",{"url":"https://cdn.test/live","live_photo_url":"https://cdn.test/mov"}],"audio_url":"https://cdn.test/music","cover_url":"https://cdn.test/img","subtitles":[{"start":0,"end":2,"text":"一句话"}]}}`), &response)
	if err != nil {
		t.Fatal(err)
	}
	p := Platform{Name: "抖音"}
	r, err := response.Normalize(p)
	if err != nil || len(r.Items) != 5 || r.Items[3].LiveURL == "" || len(r.Subtitles) != 1 || !r.Billable() {
		t.Fatal(r, err)
	}
	response.Data.Videos = nil
	response.Data.Video = ""
	response.Data.Images = nil
	response.Data.Preview = true
	r, err = response.Normalize(p)
	if err != nil || r.Billable() {
		t.Fatal(r, err)
	}
	response.Data.Audio = ""
	if _, err = response.Normalize(p); err == nil {
		t.Fatal("cover charged")
	}
	if _, err = response.Normalize(Platform{Name: "快手"}); err == nil {
		t.Fatal("wrong platform")
	}
}
