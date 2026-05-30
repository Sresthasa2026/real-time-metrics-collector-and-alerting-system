package collector

import (
	"bufio"
	"encoding/json"
	"io"
	"strings"

	"github.com/rs/zerolog/log"
	"github.com/yourorg/metrics-alerting/internal/models"
	"github.com/yourorg/metrics-alerting/internal/store"
)

// ReadNDJSON reads newline-delimited JSON metric samples from r and ingests them
// into the store. It blocks until r is closed or encounters a hard error.
func ReadNDJSON(r io.Reader, s *store.Store, sources *[]string, sourceSet map[string]struct{}) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 512*1024), 512*1024)

	var parsed, skipped int64
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var sample models.MetricSample
		if err := json.Unmarshal([]byte(line), &sample); err != nil {
			log.Debug().Str("line", line[:min(len(line), 120)]).Msg("skipped malformed line")
			skipped++
			continue
		}
		s.Ingest(&sample)
		if _, seen := sourceSet[sample.Source]; !seen {
			sourceSet[sample.Source] = struct{}{}
			*sources = append(*sources, sample.Source)
		}
		parsed++
		if parsed%5000 == 0 {
			log.Info().Int64("parsed", parsed).Int64("skipped", skipped).Msg("ingest progress")
		}
	}

	if err := scanner.Err(); err != nil && err != io.EOF {
		log.Error().Err(err).Msg("scanner error")
	}
	log.Info().Int64("total_parsed", parsed).Int64("total_skipped", skipped).Msg("stdin closed")
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
