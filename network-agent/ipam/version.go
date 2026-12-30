package ipam

import "encoding/json"

// DraftInput groups the editable parts of a plan. Confirmation accepts only metadata.
type DraftInput struct {
	Plan           Plan
	Form           *Division
	Devices        []Device
	Studio         *StudioForm
	Author, Reason string
}

// propose computes a candidate version without changing the ledger.
func (db State) propose(draft *DraftInput, author, reason string, local []string) (Version, Report, error) {
	var r Report
	confirm := draft == nil
	if confirm {
		if db.Draft == nil {
			return Version{}, r, ErrNoDraft
		}
		draft = &DraftInput{Plan: db.Draft.Plan, Form: db.Draft.Form, Studio: db.Draft.Studio, Devices: db.Draft.Devices}
	}
	plan := db.WithEvidence(draft.Plan)
	form, devices, studio := draft.Form, draft.Devices, draft.Studio
	if devices == nil && db.Draft != nil {
		devices = db.Draft.Devices
	}
	if studio != nil && !studio.valid() {
		r.fail("", "studio", "BAD_STUDIO", "请核对工作室设备组、数量及网口")
		return Version{}, r, ErrInvalid
	}
	merged := mergeDevices(db.Devices(), devices, plan)
	r, _ = inspectField(plan, merged, local)
	if plan.CheckShape() != nil || confirm && !r.Valid {
		return Version{}, r, ErrInvalid
	}
	if (confirm && (author == "" || reason == "")) || (author != "" && !textOK(author)) || (reason != "" && !textOK(reason)) {
		r.fail("", "author", "BAD_METADATA", "确认版本须填写有效的操作员和变更说明")
		return Version{}, r, ErrInvalid
	}
	if !confirm {
		// Changing a locked assignment takes an explicit unlock in a separate save.
		if !r.CheckLocks(db.Working(), plan) {
			return Version{}, r, ErrInvalid
		}
	}
	data, err := json.Marshal(plan)
	if err != nil || len(data) > MaxPlanBytes {
		return Version{}, r, ErrLarge
	}

	if confirm {
		form = db.Draft.Form
	}
	if form != nil && !checkForm(plan, *form, &r) {
		return Version{}, r, ErrInvalid
	}
	v := Version{Studio: studio, Revision: db.Revision + 1, Author: author, Reason: reason, Plan: plan, Form: form}
	if confirm {
		devices = merged
	}
	if devices != nil {
		if e := checkDevices(devices); e != nil {
			r.fail("", "devices", "INVALID_DEVICE", e.Error())
			return Version{}, r, ErrInvalid
		}
	}
	v.Devices = merged
	return v, r, nil
}
