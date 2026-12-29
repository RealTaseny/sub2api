//go:build integration

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestChannelMonitorProbePersistence(t *testing.T) {
	ctx := context.Background()
	repo := NewChannelMonitorRepository(integrationEntClient, integrationDB)
	m := &service.ChannelMonitor{
		Name: t.Name(), Provider: service.MonitorProviderOpenAI, APIMode: service.MonitorAPIModeResponses,
		Endpoint: "https://example.com/relay", APIKey: "encrypted", PrimaryModel: "gpt-5.4",
		Enabled: true, IntervalSeconds: 60, CreatedBy: 1, CheckMode: service.MonitorCheckModeProbe,
	}
	require.NoError(t, repo.Create(ctx, m))
	t.Cleanup(func() { require.NoError(t, repo.Delete(ctx, m.ID)) })
	loaded, err := repo.GetByID(ctx, m.ID)
	require.NoError(t, err)
	require.Equal(t, m.Provider, loaded.Provider)
	require.Equal(t, m.CheckMode, loaded.CheckMode)
	require.Equal(t, m.APIKey, loaded.APIKey)
	require.Equal(t, m.APIMode, loaded.APIMode)
	loaded.APIMode = service.MonitorAPIModeChatCompletions
	require.NoError(t, repo.Update(ctx, loaded))
	checked := time.Now().UTC().Truncate(time.Second)
	latency, ping := 125, 34
	rows := []*service.ChannelMonitorHistoryRow{
		{MonitorID: m.ID, Model: m.PrimaryModel, Status: service.MonitorStatusFailed, CheckedAt: checked.Add(-time.Minute)},
		{MonitorID: m.ID, Model: m.PrimaryModel, Status: service.MonitorStatusOperational, CheckedAt: checked, LatencyMs: &latency, PingLatencyMs: &ping},
	}
	require.NoError(t, repo.InsertHistoryBatch(ctx, rows))
	require.NoError(t, repo.MarkChecked(ctx, m.ID, checked))
	loaded, err = repo.GetByID(ctx, m.ID)
	require.NoError(t, err)
	require.Equal(t, service.MonitorAPIModeChatCompletions, loaded.APIMode)
	require.NotNil(t, loaded.LastCheckedAt)
	require.True(t, checked.Equal(*loaded.LastCheckedAt))
	history, err := repo.ListHistory(ctx, m.ID, m.PrimaryModel, 10)
	require.NoError(t, err)
	require.Len(t, history, 2)
	require.Equal(t, service.MonitorStatusOperational, history[0].Status)
	require.Equal(t, &ping, history[0].PingLatencyMs)
	latest, err := repo.ListLatestPerModel(ctx, m.ID)
	require.NoError(t, err)
	require.Len(t, latest, 1)
	require.Equal(t, service.MonitorStatusOperational, latest[0].Status)
	require.Equal(t, &latency, latest[0].LatencyMs)
	batch, err := repo.ListLatestForMonitorIDs(ctx, []int64{m.ID})
	require.NoError(t, err)
	require.Equal(t, latest, batch[m.ID])
	for _, stmt := range []string{
		"UPDATE channel_monitors SET provider='retired' WHERE id=$1",
		"UPDATE channel_monitors SET check_mode='quota' WHERE id=$1",
	} {
		_, err = integrationDB.ExecContext(ctx, stmt, m.ID)
		require.Error(t, err)
	}
}
