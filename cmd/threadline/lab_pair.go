package main

import (
	"context"
	"errors"
	"html"
	"log"
	"os"
	"path/filepath"
	"time"

	qr "github.com/skip2/go-qrcode"
	"threadline/internal/link"
)

// This directory is new and local to the operator. Never expose it through the
// HTTP server. Keep the five-minute, one-device invitation semantics intact.
func startLabPairing(ctx context.Context, db *link.Store, origin, dir string) error {
	if !filepath.IsAbs(dir) {
		return errors.New("use an absolute path for the private pairing directory")
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		return err
	}
	write := func(name string, data []byte) error {
		f, err := os.CreateTemp(dir, ".writing-")
		if err != nil {
			return err
		}
		defer os.Remove(f.Name())
		_, err = f.Write(data)
		if e := f.Close(); err == nil {
			err = e
		}
		if err != nil {
			return err
		}
		return os.Rename(f.Name(), filepath.Join(dir, name))
	}
	const head = `<!doctype html><html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><meta name="referrer" content="no-referrer"><title>ThreadKite · 安卓配对</title><style>body{font:16px/1.8 system-ui;color:#1a2640;text-align:center;margin:6vh auto;padding:0 18px;max-width:490px}img{width:min(100%,340px)}h1{font-size:26px}a{color:#4741f2;overflow-wrap:anywhere}small{color:#57647c}p{margin:8px 0}</style>`
	issue := func() error {
		token, err := db.Invite("演练机主", "owner")
		if err != nil {
			return err
		}
		address := origin + "/#" + token
		png, err := qr.Encode(address, qr.Medium, 540)
		if err != nil {
			return err
		}
		if err = write("pair.png", png); err != nil {
			return err
		}
		link := html.EscapeString(address)
		return write("pair.html", []byte(head+`<meta http-equiv="refresh" content="15"><h1>用安卓手机扫码配对</h1><p>选择 Chrome 打开，进入隔离演练。</p><img src="pair.png" alt="一次性配对码"><p>本码约在 `+time.Now().Add(5*time.Minute).Format("15:04:05")+` 失效，未配对时自动换码。</p><p><a href="`+link+`">长按或右键复制一次性链接</a></p><small>仅限本人，请勿转发。演练不会访问个人会话。</small></html>`))
	}
	if err := issue(); err != nil {
		return err
	}
	go func() {
		tick := time.NewTicker(4 * time.Second)
		defer tick.Stop()
		issued := time.Now()
		closed := func(status string) {
			_ = os.Remove(filepath.Join(dir, "pair.png"))
			_ = write("pair.html", []byte(head+"<h1>"+status+"</h1></html>"))
		}
		for {
			select {
			case <-ctx.Done():
				closed("演练已结束")
				return
			case <-tick.C:
				devices, e := db.Devices()
				if e != nil {
					continue
				}
				if len(devices) > 0 {
					closed("已配对，请在手机继续")
					log.Print("演练首台设备已配对")
					return
				}
				if time.Since(issued) > 5*time.Minute {
					if e = issue(); e != nil {
						log.Print("无法刷新演练配对码")
						return
					}
					issued = time.Now()
				}
			}
		}
	}()
	return nil
}
