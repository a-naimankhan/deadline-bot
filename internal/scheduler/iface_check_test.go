package scheduler_test

import (
	"deadline-bot/internal/delivery/telegram"
	"deadline-bot/internal/repository/postgres"
	"deadline-bot/internal/scheduler"
	"deadline-bot/internal/service"
)

var (
	_ service.NetRepo     = (*postgres.Repo)(nil)
	_ telegram.NetService = (*service.Net)(nil)
	_ scheduler.Store     = (*postgres.Repo)(nil)
	_ scheduler.Notifier  = (*telegram.Notifier)(nil)

	_ scheduler.CheckinStore    = (*postgres.Repo)(nil)
	_ scheduler.CheckinService  = (*service.Net)(nil)
	_ scheduler.CheckinNotifier = (*telegram.Notifier)(nil)
)
