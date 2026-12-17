package core

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/redis/go-redis/v9"
	"github.com/soxft/busuanzi/library/tool"
	"github.com/soxft/busuanzi/process/redisutil"
	"github.com/spf13/viper"
)

// Count increments and returns site/page counters in one Redis round trip.
func Count(ctx context.Context, host string, path string, userIdentity string) (Counts, error) {
	rk := getKeys(host, path)
	pipe := redisutil.RDB.Pipeline()

	sitePv := pipe.Incr(ctx, rk.SitePvKey)
	pagePv := pipe.ZIncrBy(ctx, rk.PagePvKey, 1, rk.PathUnique)
	pipe.PFAdd(ctx, rk.SiteUvKey, userIdentity)
	pipe.PFAdd(ctx, rk.PageUvKey, userIdentity)
	siteUv := pipe.PFCount(ctx, rk.SiteUvKey)
	pageUv := pipe.PFCount(ctx, rk.PageUvKey)

	if _, err := pipe.Exec(ctx); err != nil {
		return Counts{}, fmt.Errorf("increment counters: %w", err)
	}
	scheduleExpire(rk)

	return Counts{
		SitePv: sitePv.Val(),
		SiteUv: siteUv.Val(),
		PagePv: int64(pagePv.Val()),
		PageUv: pageUv.Val(),
	}, nil
}

// Put increments counters without returning their values.
func Put(ctx context.Context, host string, path string, userIdentity string) error {
	rk := getKeys(host, path)
	pipe := redisutil.RDB.Pipeline()

	pipe.Incr(ctx, rk.SitePvKey)
	pipe.ZIncrBy(ctx, rk.PagePvKey, 1, rk.PathUnique)
	pipe.PFAdd(ctx, rk.SiteUvKey, userIdentity)
	pipe.PFAdd(ctx, rk.PageUvKey, userIdentity)

	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("increment counters: %w", err)
	}
	scheduleExpire(rk)
	return nil
}

// Get returns counters without incrementing them in one Redis round trip.
func Get(ctx context.Context, host string, path string) (Counts, error) {
	rk := getKeys(host, path)
	pipe := redisutil.RDB.Pipeline()

	sitePv := pipe.Get(ctx, rk.SitePvKey)
	pagePv := pipe.ZScore(ctx, rk.PagePvKey, rk.PathUnique)
	siteUv := pipe.PFCount(ctx, rk.SiteUvKey)
	pageUv := pipe.PFCount(ctx, rk.PageUvKey)

	if _, err := pipe.Exec(ctx); err != nil && !errors.Is(err, redis.Nil) {
		return Counts{}, fmt.Errorf("read counters: %w", err)
	}

	sitePvValue, err := sitePv.Int64()
	if err != nil && !errors.Is(err, redis.Nil) {
		return Counts{}, fmt.Errorf("read site pv: %w", err)
	}
	pagePvValue, err := pagePv.Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		return Counts{}, fmt.Errorf("read page pv: %w", err)
	}
	if err := siteUv.Err(); err != nil {
		return Counts{}, fmt.Errorf("read site uv: %w", err)
	}
	if err := pageUv.Err(); err != nil {
		return Counts{}, fmt.Errorf("read page uv: %w", err)
	}

	scheduleExpire(rk)
	return Counts{
		SitePv: sitePvValue,
		SiteUv: siteUv.Val(),
		PagePv: int64(pagePvValue),
		PageUv: pageUv.Val(),
	}, nil
}

func scheduleExpire(rk RKeys) {
	// Avoid allocating a goroutine for every request when expiration is disabled.
	if viper.GetInt("bsz.expire") == 0 {
		return
	}
	go setExpire(rk.SiteUvKey, rk.PageUvKey, rk.SitePvKey, rk.PagePvKey)
}

func getKeys(host string, path string) RKeys {
	var siteUnique = host
	var pathUnique = path

	// 兼容旧版本
	if viper.GetBool("bsz.pathStyle") == false {
		pathUnique = host + "&" + path
	}

	// encrypt
	switch viper.GetString("bsz.Encrypt") {
	case "MD516":
		siteUnique = tool.Md5(siteUnique)[8:24]
		pathUnique = tool.Md5(pathUnique)[8:24]
	case "MD532":
		siteUnique = tool.Md5(siteUnique)
		pathUnique = tool.Md5(pathUnique)
	default:
		siteUnique = tool.Md5(siteUnique)
		pathUnique = tool.Md5(pathUnique)
	}

	redisPrefix := viper.GetString("redis.prefix")

	siteUvKey := strings.Join([]string{redisPrefix, "site_uv", siteUnique}, ":")
	pageUvKey := strings.Join([]string{redisPrefix, "page_uv", siteUnique, pathUnique}, ":")

	sitePvKey := strings.Join([]string{redisPrefix, "site_pv", siteUnique}, ":")
	pagePvKey := strings.Join([]string{redisPrefix, "page_pv", siteUnique}, ":")

	return RKeys{
		SitePvKey:  sitePvKey,
		SiteUvKey:  siteUvKey,
		PagePvKey:  pagePvKey,
		PageUvKey:  pageUvKey,
		SiteUnique: siteUnique,
		PathUnique: pathUnique,
	}
}
