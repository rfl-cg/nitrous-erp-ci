package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/google/uuid"
	"nitrous/api/internal/platform/observ"
)

var monitoresBackup = map[string]observ.Monitor{
	"base":    observ.MonitorCron("backup-base", "15 3 * * *", "America/Sao_Paulo", 10, 120),
	"uploads": observ.MonitorCron("backup-uploads", "45 3 * * *", "America/Sao_Paulo", 10, 120),
	"status":  observ.MonitorCron("backup-status", "5 * * * *", "America/Sao_Paulo", 10, 15),
}

// reportarBackup recebe apenas o tipo do cron, status, ID e duração.
// A saída do backup fica no log local.
func reportarBackup(args []string) (err error) {
	if len(args) == 0 {
		return errors.New("informe o tipo de backup")
	}
	tipo := args[0]
	monitor, agendado := monitoresBackup[tipo]
	if !agendado && tipo != "provisorio" {
		return errors.New("tipo de backup desconhecido")
	}
	var id, status string
	var duracao time.Duration
	switch {
	case len(args) == 1:
		status = "error" // Compatibilidade com o cron anterior e o provisório.
	case len(args) == 2 && agendado && args[1] == "in_progress":
		status = args[1]
	case len(args) == 4 && agendado && (args[1] == "ok" || args[1] == "error"):
		status, id = args[1], args[2]
		if id != "" {
			if _, err := uuid.Parse(id); err != nil || len(id) != 32 {
				return errors.New("ID de check-in inválido")
			}
		}
		segundos, err := strconv.ParseUint(args[3], 10, 32)
		if err != nil {
			return errors.New("duração de backup inválida")
		}
		duracao = time.Duration(segundos) * time.Second
	default:
		return errors.New("check-in de backup inválido")
	}
	ctx := context.Background()
	obs, err := observ.Abrir(ctx, os.Getenv("NITROUS_ENV"))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, obs.Fechar()) }()
	if status == "in_progress" {
		if id = obs.IniciarCheckIn(monitor); id != "" {
			fmt.Println(id)
		}
		return nil
	}
	obs.TerminarCheckIn(monitor, id, status == "ok", duracao)
	if status == "error" {
		observ.Falha(obs.Contexto(ctx), "backup."+tipo, errors.New("falha no backup"))
	}
	return nil
}
