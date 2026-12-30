package collector

import (
	"math"
	"strings"
)

// A profile can only read fixed paths through the bounded poll supplied by the transport.
type readProfile interface{ collect(*devicePoll) }
type cameraProfile struct{}
type deckProfile struct{}
type dxxProfile struct{}
type devicePoll struct {
	read            func(string) (any, string)
	token           string
	invalid, denied bool
	r               Reading
}

func (p *devicePoll) get(path string) any {
	if p.denied {
		return nil
	}
	result, state := p.read(path)
	if state == "denied" {
		p.denied = true
	}
	if state == "invalid" {
		p.invalid = true
	}
	return result
}
func (p *devicePoll) obj(path string) map[string]any { v, _ := p.get(path).(map[string]any); return v }
func (p *devicePoll) text(name string, v any) {
	if str := cleanLabel(v); str != "" && (p.token == "" || !strings.Contains(str, p.token)) {
		p.r.Details[name] = str
	}
}
func (p *devicePoll) number(name string, v any, min, max float64) {
	n, ok := v.(float64)
	if ok && n >= min && n <= max && math.Trunc(n) == n {
		p.r.Values[name] = n
	} else if v != nil {
		p.r.Missing[name] = "invalid"
		p.invalid = true
	}
}
func (p *devicePoll) boolean(name string, v any) {
	if b, ok := v.(bool); ok {
		p.r.Values[name] = b
	} else if v != nil {
		p.r.Missing[name] = "invalid"
		p.invalid = true
	}
}

const api = "/control/api/v1"

func (p *devicePoll) product() {
	product := p.obj(api + "/system/product")
	p.text("model", product["productName"])
	p.text("version", product["softwareVersion"])
	format := p.obj(api + "/system/videoFormat")
	p.text("format", format["name"])
	p.number("frame_width", format["width"], 1, 65536)
	p.number("frame_height", format["height"], 1, 65536)
	p.boolean("recording", p.obj(api + "/transports/0/record")["recording"])
}
func (cameraProfile) collect(p *devicePoll) {
	p.product()
	p.number("iso", p.obj(api + "/video/iso")["iso"], 1, 10000000)
	p.number("white_balance", p.obj(api + "/video/whiteBalance")["whiteBalance"], 1, 100000)
	p.number("gain_db", p.obj(api + "/video/gain")["gain"], -128, 128)
	shutter := p.obj(api + "/video/shutter")
	p.number("shutter_speed", shutter["shutterSpeed"], 1, 10000000)
	if a, ok := shutter["shutterAngle"].(float64); ok && a > 0 && a <= 360 {
		p.r.Values["shutter_angle"] = a
	}
	p.text("timecode", p.obj(api + "/transports/0/timecode")["display"])
}
func (deckProfile) collect(p *devicePoll) {
	p.product()
	p.boolean("playing", p.get(api+"/transports/0/play"))
	p.number("uptime", p.obj(api + "/system/uptime")["uptimeSeconds"], 0, 1e12)
	if media, ok := p.obj(api + "/media/workingset")["workingset"].([]any); ok {
		p.r.Values["media_slots"] = len(media)
		for _, entry := range media {
			slot, _ := entry.(map[string]any)
			if slot["activeDisk"] != true && len(media) != 1 {
				continue
			}
			p.number("remaining_bytes", slot["remainingSpace"], 0, 1<<53)
			p.number("remaining_seconds", slot["remainingRecordTime"], 0, 1e12)
			break
		}
	}
	p.text("timecode", p.obj(api + "/transports/0/timecode")["display"])
}
func (dxxProfile) collect(p *devicePoll) {
	info := p.obj("/api/info/get")
	p.text("model", info["device_name"])
	p.text("firmware", info["firmware_version"])
	p.text("version", info["software_version"])
	if items, ok := p.obj("/api/preview/get")["position"].([]any); ok {
		p.r.Values["preview_count"] = len(items)
		if len(items) == 1 {
			preview, _ := items[0].(map[string]any)
			p.text("preview_format", preview["resolution"])
			if v, ok := preview["status"].(float64); ok && math.Trunc(v) == v && v >= 0 && v <= 255 {
				p.r.Values["preview_status"] = v
			}
		}
	}
	if items, ok := p.get("/api/output/list").([]any); ok {
		p.r.Values["output_count"] = len(items)
	}
}
