package observ

import (
	"context"
	"time"

	"github.com/getsentry/sentry-go"
)

// Monitor descreve a agenda esperada pelo Sentry, em minutos ou crontab.
type Monitor struct {
	Slug   string
	config sentry.MonitorConfig
}

func MonitorIntervalo(slug string, intervalo time.Duration, margem, limite int64) Monitor {
	return Monitor{slug, sentry.MonitorConfig{
		Schedule:      sentry.IntervalSchedule(int64(intervalo/time.Minute), sentry.MonitorScheduleUnitMinute),
		CheckInMargin: margem, MaxRuntime: limite,
	}}
}

func MonitorCron(slug, cron, fuso string, margem, limite int64) Monitor {
	return Monitor{slug, sentry.MonitorConfig{
		Schedule: sentry.CrontabSchedule(cron), Timezone: fuso,
		CheckInMargin: margem, MaxRuntime: limite,
	}}
}

// RodarJob mantém o erro e o comportamento de pânico do job. O status começa
// como erro para que um pânico também feche o check-in. Ao desligar, deixa o check-in aberto.
func RodarJob(ctx context.Context, monitor Monitor, executar func() error) error {
	o, _ := ctx.Value(observKey{}).(*Observ)
	if o == nil {
		return executar()
	}
	inicio := time.Now()
	id := o.IniciarCheckIn(monitor)
	var ok bool
	defer func() {
		if ctx.Err() == nil {
			o.TerminarCheckIn(monitor, id, ok, time.Since(inicio))
		}
	}()
	err := executar()
	ok = err == nil
	return err
}

func (o *Observ) IniciarCheckIn(monitor Monitor) string {
	if o == nil || (o.monitores != nil && !o.monitores[monitor.Slug]) {
		return ""
	}
	id := o.client.CaptureCheckIn(&sentry.CheckIn{
		MonitorSlug: monitor.Slug, Status: sentry.CheckInStatusInProgress,
	}, &monitor.config, nil)
	if id == nil {
		return ""
	}
	return string(*id)
}

func (o *Observ) TerminarCheckIn(monitor Monitor, id string, ok bool, duracao time.Duration) {
	if o == nil || id == "" {
		return
	}
	status := sentry.CheckInStatusError
	if ok {
		status = sentry.CheckInStatusOK
	}
	o.client.CaptureCheckIn(&sentry.CheckIn{
		ID: sentry.EventID(id), MonitorSlug: monitor.Slug, Status: status, Duration: duracao,
	}, nil, nil)
}
