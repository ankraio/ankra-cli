package pagestest

import (
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"ankra/internal/client"
)

// trafficPath is the read of every site's visits.
const trafficPath = "/api/v1/org/pages/traffic"

// trafficState is what the fake counted. The zero value is an organisation
// traffic is not on for.
type trafficState struct {
	isOn    bool
	isOlder bool
	// refusal is the code every read of one site is refused with.
	refusal string
	sites   map[string]client.PagesSiteTraffic
	list    client.PagesTrafficList
	csv     map[string]string
	// days is the days each read asked for, as sent; empty for none.
	days []string
}

// CountTraffic turns traffic on and sets what the site's read answers.
func (fake *Server) CountTraffic(traffic client.PagesSiteTraffic, csv string) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.traffic.isOn = true
	if fake.traffic.sites == nil {
		fake.traffic.sites, fake.traffic.csv = map[string]client.PagesSiteTraffic{}, map[string]string{}
	}
	fake.traffic.sites[traffic.Site], fake.traffic.csv[traffic.Site] = traffic, csv
}

// ListTraffic turns traffic on and sets what the read of every site answers.
func (fake *Server) ListTraffic(list client.PagesTrafficList) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.traffic.isOn, fake.traffic.list = true, list
}

// RefuseTraffic refuses every read of one site's traffic with the code.
func (fake *Server) RefuseTraffic(code string) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.traffic.isOn, fake.traffic.refusal = true, code
}

// LackTraffic makes the fake a platform from before site traffic: it has none
// of its routes.
func (fake *Server) LackTraffic() {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.traffic.isOlder = true
}

// TrafficDays answers the days each traffic read asked for, as sent.
func (fake *Server) TrafficDays() []string {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	return slices.Clone(fake.traffic.days)
}

// serveTraffic answers the traffic routes as the platform does, and reports
// whether the request was for one.
func (fake *Server) serveTraffic(writer http.ResponseWriter, request *http.Request) bool {
	path := request.URL.Path
	siteName, route, isSiteRead := strings.Cut(strings.TrimPrefix(path, sitesPrefix+"/"), "/traffic")
	isSiteRead = isSiteRead && strings.HasPrefix(path, sitesPrefix+"/") && (route == "" || route == "/export")
	if request.Method != http.MethodGet || (path != trafficPath && !isSiteRead) {
		return false
	}
	if fake.traffic.isOlder {
		http.NotFound(writer, request)
		return true
	}
	if !fake.traffic.isOn {
		writeProblem(writer, http.StatusNotFound, client.PagesCodeTrafficUnavailable,
			"Site traffic is not on for your organisation.", nil)
		return true
	}
	days, most := request.URL.Query().Get("days"), client.MaxPagesTrafficListDays
	if isSiteRead {
		most = client.MaxPagesSiteTrafficDays
	}
	if asked, parseError := strconv.Atoi(days); days != "" && (parseError != nil || asked < 1 || asked > most) {
		writeProblem(writer, http.StatusBadRequest, client.PagesCodeInvalidRequest, "days is out of range.", nil)
		return true
	}
	fake.traffic.days = append(fake.traffic.days, days)
	if !isSiteRead {
		writeJSON(writer, http.StatusOK, fake.traffic.list)
		return true
	}
	if fake.traffic.refusal != "" {
		status := http.StatusForbidden
		if fake.traffic.refusal == client.PagesCodePageAccessUndecided {
			status = http.StatusServiceUnavailable
		}
		writeProblem(writer, status, fake.traffic.refusal, "Refused.", nil)
		return true
	}
	traffic, exists := fake.traffic.sites[siteName]
	if !exists {
		writeProblem(writer, http.StatusNotFound, client.PagesCodeSiteNotFound, "No such site.", nil)
		return true
	}
	if route == "/export" {
		writer.Header().Set("Content-Type", "text/csv; charset=utf-8")
		_, _ = io.WriteString(writer, fake.traffic.csv[siteName])
		return true
	}
	writeJSON(writer, http.StatusOK, traffic)
	return true
}
