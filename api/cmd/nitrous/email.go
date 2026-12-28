package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"
	"time"

	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/texto"
)

func emailTeste(ctx context.Context, cfg config.Config, args []string) error {
	flags := flag.NewFlagSet("email-teste", flag.ContinueOnError)
	para := flags.String("para", "", "endereço de destino")
	if err := flags.Parse(args); err != nil {
		return err
	}
	destino := strings.TrimSpace(*para)
	if !texto.EmailValido(destino) || flags.NArg() != 0 {
		return errors.New("uso: nitrous email-teste --para <e-mail>")
	}
	if cfg.SMTPAddr == "" {
		return errors.New("envio de e-mail não configurado: preencha NITROUS_SMTP_ADDR")
	}
	ctx, cancelar := context.WithTimeout(ctx, 30*time.Second)
	defer cancelar()

	d, err := db.Open(ctx, cfg.DatabaseURL, cfg.DatabaseSysURL, db.LimitesEmSegundos(cfg.DBStatementTimeoutS, cfg.DBIdleTxTimeoutS, cfg.DBLockTimeoutS))
	if err != nil {
		return err
	}
	defer d.Close()

	smtp, _ := mail.NovaPlataforma(cfg, d)
	if err := smtp.Enviar(ctx, mail.Msg{
		Para: destino, Assunto: "Teste de e-mail · Nitrous ERP",
		Corpo: "Este e-mail confirma que o SMTP da plataforma Nitrous ERP aceitou o envio de teste.",
	}); err != nil {
		return err
	}
	fmt.Println("E-mail de teste aceito pelo servidor SMTP.")
	return nil
}
