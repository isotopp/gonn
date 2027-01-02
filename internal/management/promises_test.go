package management

import (
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strconv"

	"github.com/isotopp/gonn/internal/apirecord"
	"github.com/isotopp/gonn/internal/metrichistory"
)

// PeersPaths are the paths of the peers' interface, sorted.
func (s *Service) PeersPaths() []string {
	var paths []string
	for path := range s.peersCalls() {
		paths = append(paths, path)
	}
	slices.Sort(paths)
	return paths
}

// Promises lists what the peers' interface promises. calls are its methods
// and paths. needed tells whether a call refuses a request without a field.
func Promises(calls []string, needed func(call, path string) bool) (apirecord.Record, error) {
	types := map[string]struct{ in, out reflect.Type }{
		"GET " + subscriptionRoute: {nil, reflect.TypeFor[SubscriptionAPIView]()},
		"PUT " + subscriptionRoute: {reflect.TypeFor[subscriptionUpdate](), reflect.TypeFor[SubscriptionAPIView]()},
		"GET " + statisticsRoute:   {nil, reflect.TypeFor[PeerStatisticsView]()},
	}
	special := map[reflect.Type]string{reflect.TypeFor[metrichistory.Values](): "array of number or null"}
	var record apirecord.Record
	for _, call := range calls {
		record = append(record, apirecord.Entry{Section: call})
		known, ok := types[call]
		if !ok {
			return nil, fmt.Errorf("%s is a new call. Its types belong in promises_test.go", call)
		}
		if known.in != nil {
			fields, err := apirecord.Fields(known.in, special)
			if err != nil {
				return nil, err
			}
			record = append(record, apirecord.Request(call, fields, func(path string) bool { return needed(call, path) })...)
		}
		fields, err := apirecord.Fields(known.out, special)
		if err != nil {
			return nil, err
		}
		record = append(record, apirecord.Answer(call, "answer", http.StatusOK, fields)...)
	}
	record = append(record, apirecord.Entry{Section: apirecord.Errors})
	for _, refused := range refusals[accepted+1:] {
		record = append(record, apirecord.Error(strconv.Quote(refused.text), refused.status))
	}
	return record, nil
}
