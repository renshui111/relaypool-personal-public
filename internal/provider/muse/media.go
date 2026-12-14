package muse

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
	"github.com/relaypool/relaypool/internal/provider"
)

func (c *Client) attachment(ctx context.Context, src, kind string) (string, error) {
	script := `(async()=>{
 if(location.origin!==` + literal(c.site) + `)return "";
 const url=new URL(` + literal(src) + `,location.href);
 if(!["https:","blob:","data:"].includes(url.protocol))return "";
 const r=await fetch(url.href,{credentials:"same-origin",redirect:"error"});
 if(!r.ok)return "";
 const file=await r.blob();
 if(file.size<1||file.size>24*1024*1024||!file.type.startsWith(` + literal(kind+"/") + `))return "";
 return new Promise(resolve=>{const f=new FileReader();f.onload=()=>resolve(f.result.split(",")[1]);f.onerror=()=>resolve("");f.readAsDataURL(file)})})()`
	var b64 string
	if chromedp.Run(ctx, chromedp.Evaluate(script, &b64, func(p *runtime.EvaluateParams) *runtime.EvaluateParams { return p.WithAwaitPromise(true) })) != nil || b64 == "" {
		return "", errors.New("无法读取媒体附件")
	}
	return b64, nil
}

type videoJob struct {
	owner   string
	cancel  context.CancelFunc
	expires time.Time
	status  string
	data    []byte
}

func (c *Client) GenerateMedia(ctx context.Context, cred provider.Credential, in provider.MediaRequest) (*provider.MediaResult, error) {
	if cred.Field("muse_mode") != app {
		return c.Client.GenerateMedia(ctx, cred, in)
	}
	id := cred.Field("muse_profile")
	if in.Model != "muse-"+in.Kind {
		return nil, provider.MediaInvalid("请选择 muse-image 或 muse-video")
	}
	result := &provider.MediaResult{Created: time.Now().Unix(), Model: in.Model}
	if in.JobID != "" {
		c.mu.Lock()
		defer c.mu.Unlock()
		job := c.jobs[in.JobID]
		if job == nil || job.owner != id || time.Now().After(job.expires) {
			return nil, provider.MediaInvalid("当前 Muse 视频任务已失效")
		}
		result.Status = job.status
		if job.status == "done" {
			result.Video = &provider.MediaAsset{}
			if in.Download {
				result.Content = io.NopCloser(bytes.NewReader(job.data))
			}
		}
		return result, nil
	}
	var prompt string
	if json.Unmarshal(in.Params["prompt"], &prompt) != nil || strings.TrimSpace(prompt) == "" || len(prompt) > 32000 {
		return nil, provider.MediaInvalid("生成描述为空或过长")
	}
	for key := range in.Params {
		if key != "prompt" && key != "model" && !(key == "response_format" && string(in.Params[key]) == `"b64_json"` && in.Kind == "image") {
			return nil, provider.MediaInvalid("内置 Muse App 只支持文字描述，图片返回 Base64")
		}
	}
	if in.Kind == "image" {
		ctx, stop := context.WithTimeout(ctx, 4*time.Minute)
		defer stop()
		b64, err := c.turn(ctx, id, "Generate one image: "+prompt, "image")
		if err != nil {
			return nil, &provider.Failure{Status: 502, Message: "Muse App 未返回有效图片", NoRetry: true}
		}
		result.Data = []provider.MediaAsset{{Base64: b64}}
		return result, nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, j := range c.jobs {
		if time.Now().After(j.expires) {
			delete(c.jobs, k)
		} else if j.owner == id && j.status == "pending" {
			return nil, provider.MediaInvalid("此账号已有视频正在生成")
		}
	}
	if len(c.jobs) >= 16 || c.ctx.Err() != nil {
		return nil, provider.MediaInvalid("视频任务已满或网关正在关闭")
	}
	task, stop := context.WithTimeout(c.ctx, 10*time.Minute)
	job := &videoJob{owner: id, cancel: stop, status: "pending", expires: time.Now().Add(30 * time.Minute)}
	key := newID()
	result.RequestID = key
	result.Status = "pending"
	c.jobs[key] = job
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		defer stop()
		data, err := c.turn(task, id, "Generate a video: "+prompt, "video")
		raw, decodeErr := base64.StdEncoding.DecodeString(data)
		c.mu.Lock()
		defer c.mu.Unlock()
		if err != nil || decodeErr != nil || len(raw) < 8 || string(raw[4:8]) != "ftyp" {
			job.status = "failed"
			return
		}
		job.data = raw
		job.status = "done"
	}()
	time.AfterFunc(30*time.Minute, func() { c.mu.Lock(); delete(c.jobs, key); c.mu.Unlock() })
	return result, nil
}

var pct = regexp.MustCompile(`(?i)([0-9]+(?:\.[0-9]+)?)\s*%\s*(?:used|已用|已使用)|已(?:使)?用\s*([0-9]+(?:\.[0-9]+)?)\s*%`)

func (c *Client) FetchQuota(ctx context.Context, cred provider.Credential) (provider.QuotaSnapshot, error) {
	if cred.Field("muse_mode") == code {
		return codeQuota(cred, time.Now()), nil
	}
	if cred.Field("muse_mode") != app {
		return c.Client.FetchQuota(ctx, cred)
	}
	out := provider.QuotaSnapshot{State: "unknown", Message: "未读到 Muse App 用量窗口"}
	var text string
	err := c.page(ctx, cred.Field("muse_profile"), false, func(tab context.Context) error {
		if err := c.ready(tab, false); err != nil {
			return err
		}
		script := `(()=>{if(location.origin!==` + literal(c.site) + `)return "";
 const dialog=document.querySelector('[role=dialog],[aria-modal=true]');
 if(dialog){const text=dialog.innerText||"";
 return /(?:^|\n)\s*(?:usage|用量|使用量)\s*(?:\n|$)/i.test(text)&&text.includes("%")?text:"";}
 const labels=["Settings","设置","設定"];
 const btn=[...document.querySelectorAll('[role=menuitem]')].find(b=>labels.some(x=>b.innerText.trim().startsWith(x)))||document.querySelector('[data-testid=hatch-dock-more]')||[...document.querySelectorAll('button')].find(b=>labels.includes(b.ariaLabel));
 if(btn)btn.click();return ""})()`
		return chromedp.Run(tab, chromedp.Poll(script, &text, chromedp.WithPollingInterval(500*time.Millisecond), chromedp.WithPollingTimeout(5*time.Second)))
	})
	if err != nil {
		return out, nil
	}
	return parseAppUsage(text), nil
}

var extraTokens = regexp.MustCompile(`(?i)([0-9]+(?:\.[0-9]+)?)\s*([KMB万萬亿億]?)\s*(?:tokens?\s+left|个?令牌|個?憑證|個?符元)`)

func parseAppUsage(text string) provider.QuotaSnapshot {
	out := provider.QuotaSnapshot{State: "unknown", Message: "未读到 Muse App 用量窗口"}
	// Do not store the dialog text: it also contains personal information.
	active := false
	label := "Muse App 套餐"
	seen := map[string]bool{}
	for _, raw := range strings.Split(strings.ReplaceAll(text, "\u00a0", " "), "\n") {
		line := strings.ToLower(strings.TrimSpace(raw))
		switch line {
		case "usage", "用量", "使用量":
			active = true
			continue
		case "language", "语言", "語言", "appearance", "外观", "外觀":
			active = false
		}
		if !active {
			continue
		}
		switch {
		case strings.Contains(line, "weekly"), strings.Contains(line, "每周"), strings.Contains(line, "每週"), strings.Contains(line, "每星期"):
			label = "Muse App 每周额度"
		case strings.Contains(line, "5-hour"), strings.Contains(line, "5 hour"), strings.Contains(line, "5 小时"), strings.Contains(line, "5 小時"):
			label = "Muse App 5 小时额度"
		case strings.Contains(line, "additional tokens"), strings.Contains(line, "extra tokens"), strings.Contains(line, "额外"), strings.Contains(line, "額外"):
			label = "Muse App 额外令牌"
		}
		if m := pct.FindStringSubmatch(line); len(m) == 3 && !seen[label] {
			used, err := strconv.ParseFloat(m[1]+m[2], 64)
			if err == nil && used <= 100 {
				out.Amounts = append(out.Amounts, percentAmount(label, used))
				seen[label] = true
			}
		}
		if label == "Muse App 额外令牌" && !seen["tokens"] {
			m := extraTokens.FindStringSubmatch(line)
			if len(m) != 3 {
				continue
			}
			n, err := strconv.ParseFloat(m[1], 64)
			n *= map[string]float64{"": 1, "k": 1e3, "m": 1e6, "b": 1e9, "万": 1e4, "萬": 1e4, "亿": 1e8, "億": 1e8}[m[2]]
			if err == nil && n >= 0 && n <= 1e15 {
				out.Amounts = append(out.Amounts, provider.QuotaAmount{Label: "Muse App 剩余额外令牌", Unit: "tokens", Remaining: &n})
				seen["tokens"] = true
			}
		}
	}
	if len(out.Amounts) > 0 {
		out.State = "ok"
		out.Message = "来自 Muse App 设置页的用量窗口"
	}
	return out
}
