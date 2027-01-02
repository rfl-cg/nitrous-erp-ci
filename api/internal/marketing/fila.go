package marketing

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/espera"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/linkpublico"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/platform/retencao"
	"nitrous/api/internal/platform/texto"
)

const cotaPromocoes = 270

func (s *Service) Iniciar(ctx context.Context) <-chan struct{} {
	pronto := make(chan struct{})
	jobs.Go(ctx, "marketing: fila", func() {
		defer close(pronto)
		var deslocamento time.Duration
		intervalo := time.Minute
		_, fake := s.sender.(mail.PromocaoSMTP)
		if fake {
			intervalo = 2 * time.Second
		}
		//jobs:ok ticker (1 min; 2 s nos testes) com expurgo diário no mesmo laço: não cabe em jobs.Periodica
		t := time.NewTicker(intervalo)
		defer t.Stop()
		//jobs:ok ticker (1 min; 2 s nos testes) com expurgo diário no mesmo laço: não cabe em jobs.Periodica
		monitor := observ.MonitorIntervalo("marketing-fila", time.Minute, 3, 3)
		rotina := jobs.Rotina{Rotulo: "marketing: fila", Monitor: monitor, AtrasoInicial: intervalo, Intervalo: intervalo, ErroJaRegistrado: true}
		jobs.Anunciar(ctx, rotina)
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if err := jobs.Acompanhada(ctx, rotina, func(ctx context.Context) error {
					for i := 0; i < 20; i++ {
						agora := time.Now()
						if fake {
							agora, deslocamento = relogioSimulado(agora, deslocamento)
						}
						continuar, err := s.RodarFila(ctx, agora)
						if !continuar || err != nil {
							return err
						}
						if err := espera.Dormir(ctx, time.Second); err != nil {
							return err
						}
					}
					return nil
				}); err != nil && ctx.Err() == nil {
					slog.ErrorContext(ctx, "marketing: rodada da fila", "err", err)
				}
			}
		}
	})
	return pronto
}

// relogioSimulado leva o relógio do envio simulado (Mailpit, dev e E2E) para dentro da janela das 8h às 20h da Bahia.
// O deslocamento só cresce: o relógio nunca volta, porque a fila espera 1 s depois da última tentativa gravada
// (um relógio fixo nas 10h travava a fila depois do primeiro envio da noite).
func relogioSimulado(real time.Time, deslocamento time.Duration) (time.Time, time.Duration) {
	agora := real.Add(deslocamento)
	if local := agora.In(br.Local()); local.Hour() < 8 || local.Hour() >= 20 {
		alvo := time.Date(local.Year(), local.Month(), local.Day(), 10, 0, 0, 0, br.Local())
		if !alvo.After(agora) {
			alvo = alvo.AddDate(0, 0, 1)
		}
		deslocamento += alvo.Sub(agora)
		agora = alvo
	}
	return agora, deslocamento
}

type itemFila struct{ empresa, campanha uuid.UUID }

func (s *Service) RodarFila(ctx context.Context, agora time.Time) (continuar bool, err error) {
	local := agora.In(br.Local())
	if s.sender == nil || !s.sender.Ativo() {
		return false, nil
	}
	dia := diaCota(agora)
	// A trava permanece até a resposta do provedor. A transação da empresa confirma o envio e a cota separadamente.
	err = s.db.SysTx(ctx, func(sys pgx.Tx) error {
		if trava, err := tentarTravaEnvios(ctx, sys); err != nil || !trava {
			return err
		}
		if _, err := s.db.Sys.Exec(ctx, `UPDATE mk_envios SET situacao='erro',ultimo_erro='O envio foi interrompido sem confirmação do provedor.'
			WHERE situacao='processando' AND tentar_em < now()-interval '5 minutes'`); err != nil {
			return err
		}
		if local.Hour() < 8 || local.Hour() >= 20 {
			return nil
		}
		pausada, err := contaPausada(ctx, sys, agora)
		if err != nil || pausada {
			return err
		}
		var usados, sistema int
		var ultima *uuid.UUID
		var ultimaTentativa *time.Time
		err = sys.QueryRow(ctx, `SELECT enviados_promocao,enviados_sistema,ultima_empresa,ultima_tentativa
			FROM mk_cota_diaria WHERE dia=$1::text::date`, dia).Scan(&usados, &sistema, &ultima, &ultimaTentativa)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if ultimaTentativa != nil && agora.Before(ultimaTentativa.Add(time.Second)) {
			return nil
		}
		temCota := usados < 300-max(30, sistema)
		rows, err := sys.Query(ctx, `SELECT tenant_id,id FROM mk_campanhas WHERE situacao='enviando' OR (situacao='agendada' AND agendada_para<=$1 AND $3)
			ORDER BY (tenant_id<=coalesce($2,'00000000-0000-0000-0000-000000000000'::uuid)),tenant_id,prioritaria DESC,coalesce(iniciada_em,agendada_para),id`, agora, ultima, temCota)
		if err != nil {
			return err
		}
		itens, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (i itemFila, err error) { err = row.Scan(&i.empresa, &i.campanha); return })
		if err != nil {
			return err
		}
		for _, i := range itens {
			c := authctx.With(ctx, authctx.Principal{TenantID: i.empresa, Nome: "Fila de promoções", Tipo: "sistema", Canal: "agendador"})
			envio, preparou, falha := s.prepararCampanha(c, i, agora, temCota)
			if falha != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				slog.ErrorContext(c, "marketing: preparar campanha", "campanha", i.campanha, "err", falha)
				if dominio, ok := apperr.As(falha); !ok || (dominio.Kind != apperr.KindInvalid && dominio.Kind != apperr.KindConflict) {
					continue
				}
				if err := s.pausarCampanha(c, i.campanha); err != nil {
					slog.ErrorContext(c, "marketing: pausar campanha", "campanha", i.campanha, "err", err)
				}
				if _, err := s.db.Sys.Exec(ctx, `INSERT INTO mk_cota_diaria(dia,ultima_empresa) VALUES($1::text::date,$2)
					ON CONFLICT(dia) DO UPDATE SET ultima_empresa=excluded.ultima_empresa`, dia, i.empresa); err != nil {
					return err
				}
				// As próximas empresas já estão na ordem de alternância desta rodada.
				continue
			}
			if preparou {
				continuar = true
				return nil
			}
			if envio.ID != uuid.Nil {
				provedor, falha := s.sender.EnviarPromocao(c, envio)
				global, err := s.pausarConta(ctx, agora, falha)
				if err != nil {
					return err
				}
				continuar = !global
				return s.finalizarEnvio(c, envio, provedor, agora, falha, global)
			}
		}
		return nil
	})
	return
}

func (s *Service) prepararCampanha(ctx context.Context, i itemFila, agora time.Time, temCota bool) (promocao mail.Promocao, preparou bool, err error) {
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := lerCampanha(tx.QueryRow(ctx, "SELECT "+colunasCampanha+" FROM mk_campanhas WHERE id=$1 FOR UPDATE", i.campanha))
		if err != nil {
			return err
		}
		if c.Situacao == "agendada" && c.AgendadaPara != nil && !c.AgendadaPara.After(agora) {
			preparou = true
			return s.congelarPublico(ctx, tx, c, agora)
		} else if c.Situacao != "enviando" {
			return nil
		}
		var envio, cliente uuid.UUID
		var email string
		err = tx.QueryRow(ctx, `SELECT id,coalesce(cliente_id,'00000000-0000-0000-0000-000000000000'::uuid),email FROM mk_envios
			WHERE campanha_id=$1 AND situacao='fila' AND tentar_em<=$2
			AND ($3 OR cota_dia=($2::timestamptz AT TIME ZONE 'UTC')::date) ORDER BY tentar_em,id LIMIT 1`, c.ID, agora, temCota).Scan(&envio, &cliente, &email)
		if errors.Is(err, pgx.ErrNoRows) {
			return concluirCampanha(ctx, tx, c.ID, agora)
		}
		if err != nil {
			return err
		}
		nome, consentimento, elegivel, err := destinatarioElegivel(ctx, tx, cliente, email)
		if err != nil {
			return err
		}
		// Cliente antes do envio: a revogação e a exclusão também travam nessa ordem.
		var filaID uuid.UUID
		err = tx.QueryRow(ctx, `SELECT id FROM mk_envios WHERE id=$1 AND situacao='fila' FOR UPDATE`, envio).Scan(&filaID)
		if errors.Is(err, pgx.ErrNoRows) {
			return concluirCampanha(ctx, tx, c.ID, agora)
		}
		if err != nil {
			return err
		}
		suprimido := !elegivel
		if !suprimido {
			if suprimido, err = s.suprimidoNaPlataforma(ctx, email); err != nil {
				return err
			}
		}
		if suprimido {
			_, err = tx.Exec(ctx, `UPDATE mk_envios SET situacao='recusado',ultimo_erro='Consentimento revogado ou endereço bloqueado.' WHERE id=$1`, envio)
			if err != nil {
				return err
			}
			return concluirCampanha(ctx, tx, c.ID, agora)
		}
		token := s.linkDescadastroEnvio(i.empresa, cliente, email, &envio)
		descadastro := s.urlPublica + "/v1/publico/descadastro/" + token
		pagina := strings.TrimRight(s.appURL, "/") + "/d/" + token
		dias, err := linkpublico.Dias(ctx, tx, linkpublico.Promocao)
		if err != nil {
			return err
		}
		navegador := s.urlPublica + "/v1/publico/marketing/mensagem/" + s.tokenMidia(i.empresa, envio, "mensagem", &c.ID, dias)
		msg, err := s.renderCampanha(ctx, tx, c, nome, consentimento, descadastro, pagina, navegador)
		if err != nil {
			return err
		}
		msg.Para = email
		var reservou bool
		if err := tx.QueryRow(ctx, `SELECT mk_reservar_envio($1,$2)`, agora, envio).Scan(&reservou); err != nil || !reservou {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE mk_envios SET situacao='processando',tentar_em=now(),tentativas=tentativas+1,
			cota_dia=($2::timestamptz AT TIME ZONE 'UTC')::date WHERE id=$1`, envio, agora); err != nil {
			return err
		}
		promocao = mail.Promocao{Msg: msg, ID: envio, CampanhaID: c.ID, RemetenteNome: c.RemetenteNome, Descadastro: descadastro}
		return nil
	})
	return
}

func concluirCampanha(ctx context.Context, tx pgx.Tx, id uuid.UUID, agora time.Time) error {
	tag, err := tx.Exec(ctx, `UPDATE mk_campanhas SET situacao='enviada',concluida_em=$2,versao=versao+1
		WHERE id=$1 AND situacao='enviando' AND NOT EXISTS(SELECT FROM mk_envios WHERE campanha_id=$1 AND situacao IN ('fila','processando'))`, id, agora)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	return audit.Log(ctx, tx, "mk_campanha", id, "envio_concluido", nil)
}

func (s *Service) congelarPublico(ctx context.Context, tx pgx.Tx, c CampanhaMarketing, agora time.Time) error {
	if err := conferirConteudo(c); err != nil {
		return err
	}
	var lojas []uuid.UUID
	var restrito bool
	if err := tx.QueryRow(ctx, `SELECT lojas_publico,publico_restrito FROM mk_campanhas WHERE id=$1`, c.ID).Scan(&lojas, &restrito); err != nil {
		return err
	}
	candidatos, err := candidatosComLojas(ctx, tx, c.CondicoesPublicoMarketing, lojas, restrito)
	if err != nil {
		return err
	}
	var origem *uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT nao_abriu_de FROM mk_campanhas WHERE id=$1`, c.ID).Scan(&origem); err != nil {
		return err
	}
	if origem != nil {
		rows, err := tx.Query(ctx, `SELECT email FROM mk_envios WHERE campanha_id=$1 AND enviado_em IS NOT NULL AND aberto_em IS NULL`, *origem)
		if err != nil {
			return err
		}
		emails, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		permitidos := make(map[string]bool, len(emails))
		for _, email := range emails {
			permitidos[email] = true
		}
		candidatos = slices.DeleteFunc(candidatos, func(c CandidatoPublicoMarketing) bool { return !permitidos[texto.NormalizarEmail(c.Email)] })
	}
	_, err = s.iniciarEnvio(ctx, tx, c, candidatos, agora)
	return err
}

// iniciarEnvio é o começo do envio de qualquer promoção, agendada à mão ou filha de uma jornada: tira dos candidatos quem não tem
// consentimento ou está bloqueado, põe os demais na fila (mk_envios), guarda o funil e o HTML-modelo e passa a promoção a «enviando».
// Devolve quem entrou na fila.
func (s *Service) iniciarEnvio(ctx context.Context, tx pgx.Tx, c CampanhaMarketing, candidatos []CandidatoPublicoMarketing, agora time.Time) ([]CandidatoPublicoMarketing, error) {
	var funil ContagemPublicoMarketing
	elegiveis, err := s.elegiveis(ctx, candidatos, &funil)
	if err != nil {
		return nil, err
	}
	lote := &pgx.Batch{}
	for _, cnd := range elegiveis {
		lote.Queue(`INSERT INTO mk_envios(campanha_id,cliente_id,email,tentar_em) VALUES($1,$2,$3,$4)`, c.ID, cnd.ID, cnd.Email, agora)
	}
	if err := tx.SendBatch(ctx, lote).Close(); err != nil {
		return nil, err
	}
	modelo, err := s.renderCampanha(ctx, tx, c, "Cliente", nil, "", "", "")
	if err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, `UPDATE mk_campanhas SET situacao='enviando',iniciada_em=$2,funil=$3,html_final=$4,versao=versao+1 WHERE id=$1`, c.ID, agora, funil, modelo.HTML)
	if err != nil {
		return nil, err
	}
	// uma linha pelo início do envio, só com a quantidade (cada envio tem a própria situação em mk_envios)
	if len(elegiveis) > 0 {
		if err := audit.Log(ctx, tx, "mk_campanha", c.ID, "envio_iniciado", map[string]any{"quantidade": len(elegiveis)}); err != nil {
			return nil, err
		}
	}
	return elegiveis, concluirCampanha(ctx, tx, c.ID, agora)
}

func diaCota(agora time.Time) string { return agora.UTC().Format("2006-01-02") }

func contaPausada(ctx context.Context, tx pgx.Tx, agora time.Time) (bool, error) {
	var pausada bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM mk_cota_diaria WHERE pausa_ate>$1)`, agora).Scan(&pausada)
	return pausada, err
}

func (s *Service) pausarCampanha(ctx context.Context, id uuid.UUID) error {
	const motivo = "Não foi possível preparar o envio. Confira o conteúdo e o público da promoção."
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		var nome string
		var loja *uuid.UUID
		err := tx.QueryRow(ctx, `UPDATE mk_campanhas SET situacao='pausada',pausa_motivo=$2,versao=versao+1
			WHERE id=$1 AND situacao IN ('agendada','enviando') RETURNING nome,loja_id`, id, motivo).Scan(&nome, &loja)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "mk_campanha", id, "pausada_pelo_sistema", nil); err != nil {
			return err
		}
		return eventos.PublicarNaLoja(ctx, tx, eventos.PromocaoEmailPausada, id, loja, map[string]string{"nome": nome, "motivo": motivo})
	})
}

const esperaBrevo = 5 * time.Minute

// pausarConta roda com a trava global de envios e confirma a pausa antes de devolver o destinatário à fila.
func (s *Service) pausarConta(ctx context.Context, agora time.Time, falha error) (bool, error) {
	if falha == nil {
		return false, nil
	}
	ate := pgtype.Timestamptz{Time: agora.Add(esperaBrevo), Valid: true}
	motivo := "O provedor de e-mail está temporariamente indisponível."
	var brevo mail.ErroBrevo
	var rede net.Error
	switch {
	case errors.As(falha, &brevo):
		switch {
		case brevo.Status == http.StatusTooManyRequests:
			motivo = "O provedor atingiu o limite de envios."
		case brevo.Status == http.StatusUnauthorized || brevo.Status == http.StatusPaymentRequired || brevo.Status == http.StatusForbidden:
			ate.InfinityModifier = pgtype.Infinity
			motivo = "A conta de envio requer atenção da plataforma."
			observ.Falha(ctx, "marketing.brevo.conta", brevo)
			slog.ErrorContext(ctx, "marketing: envio da conta Brevo suspenso", "status", brevo.Status)
		case brevo.Status < 500 || brevo.Status >= 600:
			return false, nil
		}
	case !errors.As(falha, &rede) || rede.Timeout() || errors.Is(falha, context.Canceled):
		return false, nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_, err := s.db.Sys.Exec(ctx, `UPDATE mk_cota_diaria SET pausa_ate=$2,pausa_motivo=$3 WHERE dia=$1::text::date`,
		diaCota(agora), ate, motivo)
	return true, err
}

func (s *Service) finalizarEnvio(ctx context.Context, envio mail.Promocao, provedor string, agora time.Time, falha error, global bool) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		// A campanha vem antes do envio na ordem de travas.
		if _, err := tx.Exec(ctx, `SELECT id FROM mk_campanhas WHERE id=$1 FOR UPDATE`, envio.CampanhaID); err != nil {
			return err
		}
		if falha == nil {
			_, err := tx.Exec(ctx, `UPDATE mk_envios SET
				situacao=CASE WHEN situacao='processando' THEN 'enviado' ELSE situacao END,
				provedor_msg_id=$2,enviado_em=$3,ultimo_erro='',html=CASE WHEN cliente_id IS NOT NULL THEN $4 ELSE '' END WHERE id=$1`,
				envio.ID, provedor, agora, envio.HTML)
			if err != nil {
				return err
			}
		} else {
			situacao, motivo := "erro", "O provedor não confirmou o envio."
			var brevo mail.ErroBrevo
			switch {
			case global:
				situacao, motivo = "fila", "O provedor suspendeu temporariamente os envios da plataforma."
			case errors.As(falha, &brevo) && (brevo.Status == http.StatusBadRequest || brevo.Status == http.StatusUnprocessableEntity):
				motivo = "O provedor recusou a mensagem."
			}
			_, err := tx.Exec(ctx, `UPDATE mk_envios SET situacao=$2,ultimo_erro=$3,tentar_em=$4 WHERE id=$1 AND situacao='processando'`,
				envio.ID, situacao, motivo, agora)
			if err != nil {
				return err
			}
		}
		return concluirCampanha(ctx, tx, envio.CampanhaID, agora)
	})
}

// RotinaRetencao é a rotina dos eventos de e-mail (abertura, clique) no registro único (platform/retencao): uma vez por dia.
func (s *Service) RotinaRetencao() retencao.Rotina {
	return retencao.Rotina{Nome: "marketing-eventos", Tabelas: []string{"mk_eventos"}, Intervalo: 24 * time.Hour, Atraso: 2 * time.Minute,
		Regra: "eventos de e-mail de marketing com mais de 180 dias",
		Executar: func(ctx context.Context) (int64, error) {
			return retencao.EmLotes(ctx, s.db, retencao.LotePadrao, func(ctx context.Context, tx pgx.Tx, lote int) (int64, error) {
				tag, err := tx.Exec(ctx, `DELETE FROM mk_eventos WHERE id IN (SELECT id FROM mk_eventos WHERE ocorrido_em < now()-interval '180 days' LIMIT $1)`, lote)
				return tag.RowsAffected(), err
			})
		}}
}

// RegistrarEmailSistema contabiliza o SMTP compartilhado após a confirmação de entrega.
func (s *Service) RegistrarEmailSistema(ctx context.Context) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	dia := diaCota(time.Now())
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO mk_cota_diaria(dia,enviados_sistema) VALUES($1::text::date,1)
			ON CONFLICT(dia) DO UPDATE SET enviados_sistema=mk_cota_diaria.enviados_sistema+1`, dia)
		return err
	}); err != nil {
		slog.WarnContext(ctx, "marketing: contabilizar e-mail da plataforma", "err", err)
	}
}

// tentarTravaEnvios: a trava que serializa tudo o que manda pela conta de promoções (fila e aviso avulso).
func tentarTravaEnvios(ctx context.Context, sys pgx.Tx) (ok bool, err error) {
	err = sys.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(673151)`).Scan(&ok)
	return
}

// destinatarioElegivel diz se o cliente pode receber promoção neste endereço agora (ativo, com consentimento e fora dos bloqueios), e
// trava a linha dele. Devolve o nome e a data do consentimento, para o texto.
func destinatarioElegivel(ctx context.Context, tx pgx.Tx, cliente uuid.UUID, email string) (nome string, consentimento *time.Time, ok bool, err error) {
	err = tx.QueryRow(ctx, `SELECT nome,promo_email_em FROM pessoas p WHERE id=$1 AND papel='cliente' AND ativo
		AND deleted_at IS NULL AND promo_email_consentimento AND lower(btrim(email))=$2
		AND NOT EXISTS(SELECT FROM mk_bloqueios WHERE email_normalizado=$2) FOR SHARE`, cliente, email).Scan(&nome, &consentimento)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, false, nil
	}
	return nome, consentimento, err == nil, err
}

func (s *Service) suprimidoNaPlataforma(ctx context.Context, email string) (bool, error) {
	bloqueios, err := s.supressao.SupressoesMarketing(ctx, []string{email})
	return bloqueios[email], err
}
