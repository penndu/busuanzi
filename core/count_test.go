package core

import (
	"crypto/md5"
	"fmt"
	"testing"

	"github.com/spf13/viper"
)

func md5hex(value string) string {
	return fmt.Sprintf("%x", md5.Sum([]byte(value)))
}

func TestGetKeysPreservesLegacyProductionLayout(t *testing.T) {
	viper.Set("redis.prefix", "bsz_transfer")
	viper.Set("bsz.pathStyle", false)
	viper.Set("bsz.encrypt", "MD532")

	host := "blog.example.com"
	path := "/posts/1"
	keys := getKeys(host, path)
	site := md5hex(host)
	page := md5hex(host + "&" + path)

	if keys.SitePvKey != "bsz_transfer:site_pv:"+site {
		t.Errorf("unexpected site PV key: %q", keys.SitePvKey)
	}
	if keys.SiteUvKey != "bsz_transfer:site_uv:"+site {
		t.Errorf("unexpected site UV key: %q", keys.SiteUvKey)
	}
	if keys.PagePvKey != "bsz_transfer:page_pv:"+site || keys.PathUnique != page {
		t.Errorf("unexpected page PV layout: %q / %q", keys.PagePvKey, keys.PathUnique)
	}
	if keys.PageUvKey != "bsz_transfer:page_uv:"+site+":"+page {
		t.Errorf("unexpected page UV key: %q", keys.PageUvKey)
	}
}

func TestGetKeysCurrentLayout(t *testing.T) {
	viper.Set("redis.prefix", "bsz")
	viper.Set("bsz.pathStyle", true)
	viper.Set("bsz.encrypt", "MD516")

	keys := getKeys("example.com", "/a")
	site := md5hex("example.com")[8:24]
	page := md5hex("/a")[8:24]
	if keys.SitePvKey != "bsz:site_pv:"+site || keys.PathUnique != page {
		t.Fatalf("unexpected current key layout: %+v", keys)
	}
}
