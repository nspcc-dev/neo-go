package network

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nspcc-dev/neo-go/pkg/core/block"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/require"
)

func TestP2PCommandsMetricNaming(t *testing.T) {
	const cmd = CMDPing

	addCmdTimeMetric(cmd, time.Second)

	mfs, err := prometheus.DefaultGatherer.Gather()
	require.NoError(t, err)

	var foundMetric, foundHistogramType, foundCommandLabel bool
	for _, mf := range mfs {
		switch mf.GetName() {
		case "neogo_p2p_commands_time":
			foundMetric = true
			foundHistogramType = mf.GetType().String() == "HISTOGRAM"
			for _, m := range mf.GetMetric() {
				for _, l := range m.GetLabel() {
					if l.GetName() == "command" && l.GetValue() == strings.ToLower(cmd.String()) {
						require.GreaterOrEqual(t, m.GetHistogram().GetSampleCount(), uint64(1))
						foundCommandLabel = true
					}
				}
			}
		default:
			if strings.HasPrefix(mf.GetName(), "neogo_p2p_") && strings.HasSuffix(mf.GetName(), "_time") {
				t.Fatalf("obsolete per-command metric %q is still registered", mf.GetName())
			}
		}
	}

	require.True(t, foundMetric)
	require.True(t, foundHistogramType)
	require.True(t, foundCommandLabel)
}

func TestBlockQueueLengthMetric(t *testing.T) {
	s := newTestServer(t, ServerConfig{})

	require.NoError(t, s.bQueue.Put(&block.Block{Header: block.Header{Index: 1}}))
	require.NoError(t, s.bQueue.Put(&block.Block{Header: block.Header{Index: 2}}))
	require.NoError(t, s.syncBFetcherQueue.Put(&block.Block{Header: block.Header{Index: 1}}))

	mfs, err := prometheus.DefaultGatherer.Gather()
	require.NoError(t, err)

	queues := make(map[string]float64)
	for _, mf := range mfs {
		if mf.GetName() != "neogo_block_queue_length" {
			continue
		}
		for _, m := range mf.GetMetric() {
			for _, l := range m.GetLabel() {
				if l.GetName() == "queue" {
					queues[l.GetValue()] = m.GetGauge().GetValue()
				}
			}
		}
	}
	require.ElementsMatch(t, []string{"blocks", "statesync_blocks", "neofs_blocks",
		"neofs_statesync_headers", "neofs_statesync_blocks"}, slices.Collect(maps.Keys(queues)))
	require.Equal(t, float64(2), queues["blocks"])
	require.Equal(t, float64(1), queues["neofs_statesync_blocks"])
}
