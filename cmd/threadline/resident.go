package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"threadline/internal/codex"
	"threadline/internal/platform"
)

// The Windows and Linux login services run as the installing user, with
// exactly one explicitly selected local project and no terminal permission.
type profile struct {
	Project, Host, Preview, Key, Socket, Ports string
}

var domainRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)
var keyRE = regexp.MustCompile(`^[a-f0-9]{64}$`)

func (p *profile) valid() bool {
	if p.Project == "" || filepath.Dir(p.Project) == p.Project || codex.Root(p.Project) != p.Project || (p.Socket != "stdio" && p.Socket != "auto") {
		return false
	}
	if p.Ports != "" {
		for _, v := range strings.Split(p.Ports, ",") {
			port, e := strconv.Atoi(v)
			if e != nil || port < 1024 || port > 65535 {
				return false
			}
		}
	}
	if p.Host == "" {
		return p.Key == "" && p.Preview == ""
	}
	return domainRE.MatchString(p.Host) && len(p.Host) <= 253 && keyRE.MatchString(p.Key) && (p.Preview == "" || domainRE.MatchString(p.Preview) && len(p.Preview) <= 220 && p.Host != p.Preview && !strings.HasSuffix(p.Host, "."+p.Preview) && !strings.HasSuffix(p.Preview, "."+p.Host))
}

func (p *profile) importSite(path string) error {
	bad := errors.New("请选择部署助手生成的站点文件")
	info, e := os.Lstat(path)
	if e != nil || !info.Mode().IsRegular() || info.Size() > 65536 {
		return bad
	}
	data, e := os.ReadFile(path)
	if e != nil {
		return bad
	}
	seen := map[string]bool{}
	for _, line := range strings.Split(string(data), "\n") {
		name, val, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch name {
		case "DESK_HOST":
			p.Host = val
		case "THREADLINE_PREVIEW_DOMAIN":
			p.Preview = val
		case "THREADLINE_RELAY_KEY":
			p.Key = val
		default:
			continue
		}
		if seen[name] {
			return bad
		}
		seen[name] = true
	}
	if p.Host == "" || !p.valid() {
		return bad
	}
	return nil
}

func resident(ctx context.Context, mode, project, site, ports, socket string) ([]string, error) {
	base, e := os.UserConfigDir()
	if e != nil {
		return nil, e
	}
	base = filepath.Join(base, "Threadline", "Resident")
	path := filepath.Join(base, "profile.json")
	if mode == "setup" {
		if e = os.MkdirAll(base, 0700); e != nil {
			return nil, e
		}
	}
	dir, e := os.Lstat(base)
	if e != nil || !dir.IsDir() || !platform.Private(base, dir) {
		return nil, errors.New("请先用安装助手创建当前用户专属配置目录")
	}
	var p profile
	if mode == "setup" {
		if project == "" {
			return nil, errors.New("请指定授权项目目录")
		}
		project, e = filepath.Abs(project)
		if e != nil {
			return nil, e
		}
		if socket == "" {
			socket = "stdio"
		}
		p = profile{Project: codex.Root(project), Ports: ports, Socket: socket}
		if site != "" {
			if e = p.importSite(site); e != nil {
				return nil, e
			}
		}
		info, e := os.Stat(p.Project)
		if !p.valid() || e != nil || !info.IsDir() {
			return nil, errors.New("请核对项目目录和端口")
		}
		if _, e = exec.LookPath("codex"); e != nil {
			return nil, errors.New("未找到 Codex CLI")
		}
		if _, e = os.Lstat(path); e == nil {
			return nil, errors.New("已有配置。请先停止服务并备份或移走 profile.json，再更改授权")
		}
		f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			return nil, e
		}
		defer f.Close()
		if e = json.NewEncoder(f).Encode(p); e != nil {
			return nil, e
		}
		fmt.Println("已配置当前用户的 ThreadKite。仅允许所选项目，终端关闭。")
		return nil, nil
	}
	info, e := os.Lstat(path)
	if e != nil || !info.Mode().IsRegular() || info.Size() > 65536 || !platform.Private(path, info) {
		return nil, errors.New("无法安全读取常驻配置")
	}
	data, e := os.ReadFile(path)
	if e != nil || json.Unmarshal(data, &p) != nil || !p.valid() {
		return nil, errors.New("项目不可用或常驻配置无效")
	}
	if mode == "check" {
		ctx, stop := context.WithTimeout(ctx, 12*time.Second)
		defer stop()
		if p.Socket == "auto" {
			return nil, codex.Doctor(ctx, p.Project)
		}
		c, e := codex.StartStdio(ctx, p.Project)
		if e != nil {
			return nil, e
		}
		defer c.Close()
		return nil, c.Compatibility(ctx).Report()
	}
	args := []string{"-project", p.Project, "-socket", p.Socket, "-data", base, "-control"}
	if p.Host != "" {
		os.Setenv("THREADLINE_RELAY_KEY", p.Key)
		args = append(args, "-relay", "-origin", "https://"+p.Host)
		if p.Preview != "" {
			args = append(args, "-preview-domain", p.Preview)
		}
	} else {
		args = append(args, "-lan")
	}
	if p.Ports != "" {
		args = append(args, "-ports", p.Ports)
	}
	switch mode {
	case "start":
		args = append(args, "-quiet")
	case "pair":
		args = append(args, "-invite-only")
	default:
		return nil, errors.New("use -resident setup, start, check or pair")
	}
	return args, nil
}
