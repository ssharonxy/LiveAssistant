package api

import (
	"errors"
	"io"
	"net/http"
	"os"

	"github.com/liveassistant/network-agent/ipam"
)

func (s *Server) activities(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		c, err := s.IPAM.Activities()
		if err != nil {
			planningError(w, 503, "活动名单读取失败，请检查文件与权限")
			return
		}
		writeJSON(w, 200, c)
		return
	}
	if r.Method != "POST" && r.Method != "PUT" {
		planningError(w, 405, "请求方式错误")
		return
	}
	var in struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		Associate bool   `json:"associate_legacy"`
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
	if err != nil || ipam.Decode(b, &in) != nil || (r.Method == "POST") != (in.ID == "") || in.Associate && (in.Name != "" || in.ID == "") {
		planningError(w, 400, "请核对活动编号和名称")
		return
	}
	a, err := s.IPAM.SaveActivity(in.ID, in.Name, in.Associate)
	switch {
	case errors.Is(err, ipam.ErrConflict):
		planningError(w, 409, "仅可将未关联的历史规划关联到空白活动")
	case errors.Is(err, ipam.ErrInvalid):
		planningError(w, 422, "请检查活动名称或原台账内容")
	case errors.Is(err, os.ErrNotExist):
		planningError(w, 404, "活动已失效，请重新选择")
	case err != nil:
		planningError(w, 503, "活动保存失败，请检查存储权限")
	default:
		s.audit(a.ID, "活动管理", a.Name, "", 0)
		writeJSON(w, 200, a)
	}
}
