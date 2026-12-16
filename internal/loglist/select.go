// Does:  Decodes a log list and picks the logs to poll from it, or turns configured logs into descriptors.
// Holds: A descriptor taken from the list has an https URL with no trailing slash, and its names have passed CleanText.

package loglist

import (
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/ul0gic/ctsnare/internal/config"
	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/domainutil"
)

const (
	stateUsable    = "usable"
	stateQualified = "qualified"
	stateConfig    = "config"
	allOperators   = "all"
)

type logList struct {
	Timestamp time.Time      `json:"log_list_timestamp"`
	Operators []listOperator `json:"operators"`
}

type listOperator struct {
	Name      string    `json:"name"`
	Logs      []listLog `json:"logs"`
	TiledLogs []listLog `json:"tiled_logs"`
}

type listLog struct {
	Description   string `json:"description"`
	Name          string `json:"name"`
	LogID         string `json:"log_id"`
	URL           string `json:"url"`
	MonitoringURL string `json:"monitoring_url"`
	State         struct {
		Usable    *struct{} `json:"usable"`
		Qualified *struct{} `json:"qualified"`
	} `json:"state"`
	Interval *struct {
		Start time.Time `json:"start_inclusive"`
		End   time.Time `json:"end_exclusive"`
	} `json:"temporal_interval"`
}

func decodeList(data []byte) (logList, error) {
	var l logList
	if err := json.Unmarshal(data, &l); err != nil {
		return logList{}, err
	}
	return l, nil
}

func available(l logList, now time.Time) []domain.LogDescriptor {
	var logs []domain.LogDescriptor
	for _, op := range l.Operators {
		operator := domainutil.CleanText(op.Name, domain.MaxTextRunes)
		for _, lg := range op.Logs {
			if d, ok := lg.descriptor(operator, domain.LogKindRFC6962, lg.URL, now); ok {
				logs = append(logs, d)
			}
		}
		for _, lg := range op.TiledLogs {
			if d, ok := lg.descriptor(operator, domain.LogKindStatic, lg.MonitoringURL, now); ok {
				logs = append(logs, d)
			}
		}
	}
	return logs
}

func (lg listLog) descriptor(operator string, kind domain.LogKind, rawURL string, now time.Time) (domain.LogDescriptor, bool) {
	state, ok := lg.selectedState(kind)
	if !ok || (lg.Interval != nil && !lg.Interval.End.After(now)) {
		return domain.LogDescriptor{}, false
	}
	base, ok := httpsBase(rawURL)
	if !ok {
		return domain.LogDescriptor{}, false
	}
	name := lg.Description
	if name == "" {
		name = lg.Name
	}
	d := domain.LogDescriptor{
		Key:      lg.LogID,
		Name:     domainutil.CleanText(name, domain.MaxTextRunes),
		Operator: operator,
		Kind:     kind,
		URL:      base,
		State:    state,
	}
	if lg.Interval != nil {
		d.IntervalStart, d.IntervalEnd = lg.Interval.Start, lg.Interval.End
	}
	return d, true
}

func (lg listLog) selectedState(kind domain.LogKind) (string, bool) {
	switch {
	case lg.State.Usable != nil:
		return stateUsable, true
	case lg.State.Qualified != nil && kind == domain.LogKindStatic:
		return stateQualified, true
	default:
		return "", false
	}
}

func httpsBase(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return "", false
	}
	return strings.TrimRight(raw, "/"), true
}

func byOperator(logs []domain.LogDescriptor, operators []string) []domain.LogDescriptor {
	if len(operators) == 1 && strings.EqualFold(operators[0], allOperators) {
		return logs
	}
	var kept []domain.LogDescriptor
	for _, d := range logs {
		name := strings.ToLower(d.Operator)
		for _, op := range operators {
			if strings.Contains(name, strings.ToLower(op)) {
				kept = append(kept, d)
				break
			}
		}
	}
	return kept
}

func operatorNames(logs []domain.LogDescriptor) string {
	var names []string
	for _, d := range logs {
		if !slices.Contains(names, d.Operator) {
			names = append(names, d.Operator)
		}
	}
	return strings.Join(names, ", ")
}

func fromConfig(entries []config.CTLogConfig) []domain.LogDescriptor {
	logs := make([]domain.LogDescriptor, 0, len(entries))
	for _, e := range entries {
		kind := domain.LogKind(e.Type)
		if kind == "" {
			kind = domain.LogKindRFC6962
		}
		base := strings.TrimRight(e.URL, "/")
		logs = append(logs, domain.LogDescriptor{
			Key:   base,
			Name:  domainutil.CleanText(e.Name, domain.MaxTextRunes),
			Kind:  kind,
			URL:   base,
			State: stateConfig,
		})
	}
	return logs
}
