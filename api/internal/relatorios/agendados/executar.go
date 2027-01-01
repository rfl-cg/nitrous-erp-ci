package agendados

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/notificacoes"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/relatorios"
)

// ---------- job ----------

// Iniciar liga o agendador (motor comum platform/jobs): a cada minuto pergunta ao banco quais empresas têm envio na hora. Várias réplicas
// podem rodar: cada agendamento é reservado por uma concessão curta na própria linha (veja reservar), então só uma instância trabalha nele.
// A entrega é «pelo menos uma vez»: se a instância cair depois de enviar e antes de gravar o resultado, a concessão expira e o envio se repete.
func (s *Service) Iniciar(ctx context.Context) <-chan struct{} {
	return jobs.Iniciar(ctx, intervaloJob, "relatórios agendados", func(c context.Context) error { return s.Rodar(c, s.agora()) })
}

// Rodar processa os agendamentos cujo horário chegou. O papel nitrous_sys só enxerga os ids das empresas (função SECURITY DEFINER);
// o resto roda sob RLS, empresa por empresa.
func (s *Service) Rodar(ctx context.Context, agora time.Time) error {
	return jobs.PorEmpresa(ctx, s.db.Sys, `SELECT tenant_id FROM app_relatorios_agendados_pendentes($1)`, agora, "relatórios agendados", "Relatórios agendados",
		func(c context.Context) error { return s.RodarEmpresa(c, agora) })
}

// reservar faz a concessão atômica de UM agendamento por vez: a concessão vale a partir de agora, não de quando a fila começou, e só
// quem a obtém roda. Uma queda no meio libera sozinha quando ela expira.
func (s *Service) reservar(ctx context.Context, agora time.Time) (*linhaAg, error) {
	lease := agora.Add(leaseRodada).Truncate(time.Microsecond)
	var out []linhaAg
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `UPDATE relatorio_agendamentos SET lease_ate = $1 WHERE id = (
				SELECT id FROM relatorio_agendamentos WHERE ativo AND proxima_em IS NOT NULL AND proxima_em <= $2 AND (lease_ate IS NULL OR lease_ate <= $2)
				ORDER BY proxima_em, id LIMIT 1 FOR UPDATE SKIP LOCKED)
			RETURNING `+colunasAg, lease, agora)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, lerAg(ctx))
		return err
	})
	if err != nil || len(out) == 0 {
		return nil, err
	}
	return &out[0], nil
}

// RodarEmpresa roda o que está na hora na empresa do contexto, um agendamento por vez, cada um com o seu limite de tempo.
func (s *Service) RodarEmpresa(ctx context.Context, agora time.Time) error {
	var primeiro error
	for i := 0; i < maxPorRodada; i++ {
		ag, err := s.reservar(ctx, agora)
		if err != nil {
			return err
		}
		if ag == nil {
			break
		}
		c, cancelar := context.WithTimeout(ctx, tempoRodada)
		_, err = s.executar(c, *ag, agora, false)
		cancelar()
		if err != nil && primeiro == nil {
			primeiro = err
		}
	}
	return primeiro
}

// ---------- uma execução ----------

// ExecutarAgora é o «Enviar agora»: gera e envia na hora, só para quem agendou pedir. Respeita a concessão (não roda junto com o
// agendador) e não mexe no calendário do agendamento.
func (s *Service) ExecutarAgora(ctx context.Context, id uuid.UUID) (RelExecucao, error) {
	_, eu, err := sessao(ctx)
	if err != nil {
		return RelExecucao{}, err
	}
	agora := s.agora()
	lease := agora.Add(leaseRodada).Truncate(time.Microsecond)
	var ag linhaAg
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := s.obter(ctx, tx, id, eu); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `UPDATE relatorio_agendamentos SET lease_ate = $2 WHERE id = $1 AND (lease_ate IS NULL OR lease_ate <= $3) RETURNING `+colunasAg, id, lease, agora)
		if err != nil {
			return err
		}
		ag, err = pgx.CollectOneRow(rows, lerAg(ctx))
		if err == pgx.ErrNoRows {
			return apperr.Conflict("Este envio está sendo executado agora. Tente novamente em alguns minutos.")
		}
		return err
	})
	if err != nil {
		return RelExecucao{}, err
	}
	c, cancelar := context.WithTimeout(ctx, tempoRodada)
	defer cancelar()
	return s.executar(c, ag, agora, true)
}

type resultado struct {
	status        string
	erro          string
	arquivo       string
	bytes         int
	destinatarios int
	enviados      int
	pausar        string      // motivo: o agendamento pausa e o dono é avisado
	ids           []uuid.UUID // usuários que receberam
	contador      bool        // o contador recebeu
}

// executar roda um agendamento: confere o dono, gera a tabela com as permissões de cada destinatário, envia e registra. Em rodada
// agendada, também marca a próxima data (nunca repete a mesma hora) ou uma nova tentativa em caso de falha. A gravação final só vale
// se a concessão ainda for a nossa e o agendamento continuar ativo: quem pausou, editou ou apagou no meio da rodada não é desfeito.
func (s *Service) executar(ctx context.Context, ag linhaAg, agora time.Time, manual bool) (RelExecucao, error) {
	ini := agora
	previsto := ag.ProximaEm
	var r resultado
	if ag.erroFiltros != nil {
		const motivo = "Não foi possível ler os filtros salvos. Revise os filtros antes de reativar o envio."
		r = resultado{status: "pausado", erro: motivo, pausar: motivo}
	} else if !manual && previsto != nil && agora.Sub(*previsto) > janelaAtraso {
		r = resultado{status: "perdido", erro: "O servidor estava indisponível no horário programado; o envio não foi realizado."}
	} else {
		r = s.gerarEnviar(ctx, ag, agora)
	}
	fim, cancelar := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer cancelar()
	ex := RelExecucao{ID: uuid.Must(uuid.NewV7()), AgendamentoID: ag.ID, PrevistoEm: previsto, IniciadoEm: ini, Status: r.status, Erro: r.erro, Formato: ag.Formato,
		Arquivo: r.arquivo, Bytes: r.bytes, Destinatarios: r.destinatarios, Enviados: r.enviados, Manual: manual}
	if manual {
		ex.PrevistoEm = nil
	}
	err := s.db.Tx(fim, func(tx pgx.Tx) error {
		fimEm := s.agora()
		ex.ConcluidoEm = &fimEm
		if _, err := tx.Exec(fim, `INSERT INTO relatorio_execucoes (id, agendamento_id, previsto_em, iniciado_em, concluido_em, status, erro, formato, arquivo, bytes, destinatarios, enviados, manual)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`, ex.ID, ex.AgendamentoID, ex.PrevistoEm, ex.IniciadoEm, ex.ConcluidoEm, ex.Status, ex.Erro, ex.Formato,
			ex.Arquivo, ex.Bytes, ex.Destinatarios, ex.Enviados, ex.Manual); err != nil {
			return err
		}
		if _, err := tx.Exec(fim, `DELETE FROM relatorio_execucoes WHERE agendamento_id = $1 AND id NOT IN (
			SELECT id FROM relatorio_execucoes WHERE agendamento_id = $1 ORDER BY iniciado_em DESC, id DESC LIMIT $2)`, ag.ID, maxHistorico); err != nil {
			return err
		}
		if err := audit.Log(fim, tx, "relatorio_agendamento", ag.ID, "executar", map[string]any{"status": r.status, "manual": manual, "destinatarios": r.ids,
			"contador": r.contador, "bytes": r.bytes, "formato": ag.Formato, "arquivo": r.arquivo}); err != nil {
			return err
		}
		if r.pausar != "" {
			t, err := tx.Exec(fim, `UPDATE relatorio_agendamentos SET ativo = false, pausado_motivo = $2, proxima_em = NULL, lease_ate = NULL, tentativas = 0,
				ultima_em = $3, ultimo_status = 'pausado', updated_at = now() WHERE id = $1 AND lease_ate IS NOT DISTINCT FROM $4 AND ativo`, ag.ID, r.pausar, ini, ag.lease)
			if err != nil || t.RowsAffected() == 0 {
				return err
			}
			return s.avisarPausa(fim, tx, ag, r.pausar, ex.ID)
		}
		if manual {
			_, err := tx.Exec(fim, `UPDATE relatorio_agendamentos SET ultima_em = $2, ultimo_status = $3, lease_ate = NULL WHERE id = $1 AND lease_ate IS NOT DISTINCT FROM $4`, ag.ID, ini, r.status, ag.lease)
			return err
		}
		// Agendada: depois de rodar (bem ou mal), a data avança para depois de «agora»: a mesma hora não dispara duas vezes. Falha de
		// envio tenta de novo em 15 minutos, até 3 vezes.
		prox, tent := proximaExecucao(regra{ag.Frequencia, ag.Hora, valor(ag.DiaSemana), valor(ag.DiaMes)}, agora), 0
		if r.status == "falha" && ag.tentativas+1 < maxTentativas {
			prox, tent = agora.Add(esperaFalha), ag.tentativas+1
		}
		_, err := tx.Exec(fim, `UPDATE relatorio_agendamentos SET proxima_em = $2, lease_ate = NULL, tentativas = $3, ultima_em = $4, ultimo_status = $5
			WHERE id = $1 AND lease_ate IS NOT DISTINCT FROM $6 AND ativo`, ag.ID, prox, tent, ini, r.status, ag.lease)
		return err
	})
	if err != nil {
		return ex, err
	}
	if r.status == "falha" && r.pausar == "" { // pausa é condição da empresa (quem agendou já foi avisado), não defeito
		slog.ErrorContext(ctx, "relatórios agendados: falha", "agendamento", ag.ID, "erro", r.erro)
	}
	return ex, nil
}

func valor(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

// principalDe monta o contexto com o acesso ATUAL de um usuário (perms.ComoPessoa: o de hoje, não o de quando agendou, e nunca o da
// sessão de quem tocou em «Enviar agora»). Devolve o motivo quando ele não pode ser usado (não existe mais ou foi desativado).
func (s *Service) principalDe(ctx context.Context, id uuid.UUID) (context.Context, string, error) {
	var ativo bool
	out := ctx
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT ativo FROM users WHERE id = $1`, id).Scan(&ativo); err != nil || !ativo {
			return err
		}
		var err error
		out, ativo, err = perms.ComoPessoa(ctx, tx, id)
		return err
	})
	if err == pgx.ErrNoRows {
		return ctx, "O usuário não existe mais.", nil
	}
	if err != nil {
		return ctx, "", err
	}
	if !ativo {
		return ctx, "O usuário foi desativado.", nil
	}
	return out, "", nil
}

// gerarTabela produz a tabela da origem com as permissões do contexto. Custo oculto, lojas e visibilidade valem como na tela.
func (s *Service) gerarTabela(ctx context.Context, ag linhaAg, agora time.Time) (relatorios.Tabela, error) {
	ctx = relatorios.ComAgendada(ctx)
	hoje, _ := br.DataISO(br.DataEm(agora))
	switch ag.Origem {
	case "personalizado":
		if ag.PersonalizadoID == nil {
			return relatorios.Tabela{}, apperr.NotFound("Relatório personalizado")
		}
		return s.rel.TabelaPersonalizada(ctx, *ag.PersonalizadoID, ag.Filtros["loja_id"])
	case "painel":
		de, ate, ok := relatorios.PeriodoRelativoEm(ag.Periodo, hoje)
		if !ok {
			de, ate, _ = relatorios.PeriodoRelativoEm("mes_atual", hoje)
		}
		var layout uuid.UUID
		if ag.LayoutID != nil {
			layout = *ag.LayoutID
		}
		return s.painel.Tabela(ctx, layout, ag.CriadoPor, de, ate)
	}
	filtros := make(map[string]string, len(ag.Filtros)+2)
	for k, v := range ag.Filtros {
		filtros[k] = v
	}
	if de, ate, ok := relatorios.PeriodoRelativoEm(ag.Periodo, hoje); ok {
		filtros["de"], filtros["ate"] = de, ate
	}
	return s.rel.TabelaAgendada(ctx, ag.RelatorioID, relatorios.Pedido{Filtros: filtros, Colunas: ag.Colunas, Sort: ag.Sort, Order: ag.Ordem, Teto: maxLinhas})
}

// dadoOculto diz se o envio foi recusado porque o relatório depende de um dado que o perfil não mostra.
func dadoOculto(err error) (string, bool) {
	if e, ok := apperr.As(err); ok && e.Code == relatorios.CodigoDadoOculto {
		return e.Msg, true
	}
	return "", false
}

// faltaLoja diz por que a pessoa do contexto não recebe um envio filtrado por loja: restrita sem nenhuma loja ativa (viria vazio) ou sem
// acesso à loja do envio. O Painel cobre as lojas de cada um. Vazio = pode receber.
func (s *Service) faltaLoja(ctx context.Context, origem, loja string) (string, error) {
	if loja == "" && origem != "painel" {
		return "", nil
	}
	if perms.SemLoja(authctx.Atual(ctx)) {
		return "não tem acesso a nenhuma loja ativa", nil
	}
	id, err := uuid.Parse(loja)
	if err != nil { // «todas» ou Painel: as lojas da pessoa
		return "", nil
	}
	motivo := ""
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		ids, todas, err := perms.Lojas(ctx, tx)
		if err != nil || todas || slices.Contains(ids, id) {
			return err
		}
		nome, achou, err := db.NomeDe(ctx, tx, "lojas", id)
		if err != nil {
			return err
		}
		if !achou {
			return pgx.ErrNoRows
		}
		motivo = "não tem acesso à loja «" + nome + "» deste envio"
		return nil
	})
	return motivo, err
}

// semAcesso diz se o erro é de permissão ou de relatório que a pessoa não enxerga.
func semAcesso(err error) (string, bool) {
	if e, ok := apperr.As(err); ok && (e.Kind == apperr.KindForbidden || e.Kind == apperr.KindNotFound) {
		return e.Msg, true
	}
	return "", false
}

type pessoa struct {
	ID          uuid.UUID
	Nome, Email string
}

// gerarEnviar monta e envia um arquivo por destinatário, cada um gerado com as permissões DELE (quem não tem a permissão do relatório
// não recebe e a falta fica no histórico; custo só vai a quem tem relatorios.custos.ver; o contador recebe sempre sem custos).
// Quem agendou é o primeiro a ser conferido: se ele perdeu o acesso, o agendamento pausa.
func (s *Service) gerarEnviar(ctx context.Context, ag linhaAg, agora time.Time) resultado {
	c, motivo, err := s.principalDe(ctx, ag.CriadoPor)
	if err != nil {
		return resultado{status: "falha", erro: "Não foi possível conferir quem agendou: " + err.Error()}
	}
	if motivo != "" {
		m := "Quem agendou: " + texto.InicialMinuscula(motivo)
		return resultado{status: "pausado", erro: m, pausar: m}
	}
	if ag.EnviarContador {
		var atual string
		if err := s.db.Tx(c, func(tx pgx.Tx) (e error) { atual, e = emailContador(c, tx); return }); err != nil {
			return resultado{status: "falha", erro: "Não foi possível ler o e-mail do contador: " + err.Error()}
		}
		if !strings.EqualFold(atual, ag.contadorEmail) {
			m := "O e-mail do contador foi alterado após o agendamento. Confira e salve o envio novamente para retomá-lo."
			return resultado{status: "pausado", erro: m, pausar: m}
		}
	}
	loja, motivoLoja, err := s.lojaDaRodada(c, ag)
	if err != nil {
		return resultado{status: "falha", erro: "Não foi possível conferir a loja do envio: " + err.Error()}
	}
	if motivoLoja != "" {
		return resultado{status: "falha", erro: motivoLoja, pausar: motivoLoja}
	}
	if loja != "" { // só nesta rodada: o que está gravado não muda
		filtros := map[string]string{}
		for k, v := range ag.Filtros {
			filtros[k] = v
		}
		filtros["loja_id"] = loja
		ag.Filtros = filtros
	}
	if m, err := s.faltaLoja(c, ag.Origem, loja); err != nil {
		return resultado{status: "falha", erro: "Não foi possível conferir a loja do envio: " + err.Error()}
	} else if m != "" {
		m = "Quem agendou " + m + ". Devolva o acesso e retome o envio."
		return resultado{status: "falha", erro: m, pausar: m}
	}
	tDono, err := s.gerarTabela(c, ag, agora)
	if err != nil {
		if m, ok := dadoOculto(err); ok {
			m += " Ajuste o relatório ou o acesso de quem agendou e retome o envio."
			return resultado{status: "falha", erro: m, pausar: m}
		}
		if _, ok := semAcesso(err); ok {
			m := "O autor do agendamento perdeu o acesso a este relatório."
			if e, _ := apperr.As(err); e != nil && e.Kind == apperr.KindNotFound {
				m = "O relatório não existe mais ou deixou de ser visível para quem agendou."
			}
			return resultado{status: "pausado", erro: m, pausar: m}
		}
		return resultado{status: "falha", erro: "Não foi possível gerar o relatório: " + err.Error()}
	}
	if len(tDono.Linhas) > maxLinhas {
		return resultado{status: "falha", erro: fmt.Sprintf("O relatório tem %d linhas e o envio agendado aceita até %d. Refine os filtros.", len(tDono.Linhas), maxLinhas)}
	}
	pessoas, contador, err := s.destinos(c, ag)
	if err != nil {
		return resultado{status: "falha", erro: "Não foi possível ler os destinatários: " + err.Error()}
	}
	r := resultado{destinatarios: len(pessoas)}
	if contador != "" {
		r.destinatarios++
	}
	// destinos extras (CON-08): a planilha recebe a tabela de quem agendou, com as permissões dele
	extraOK, avisosExtra := s.entregarDestinos(c, ag, tDono)
	if r.destinatarios == 0 {
		if extraOK && len(avisosExtra) == 0 { // ninguém para receber o e-mail, mas a planilha foi atualizada
			r.status = "ok"
			return r
		}
		r.status, r.erro = "falha", strings.Join(append([]string{"Nenhum destinatário ativo com e-mail."}, avisosExtra...), "; ")
		return r
	}
	envio, err := mail.Preparar(c, s.mail)
	if err != nil {
		r.status, r.erro = "falha", "Envio de e-mail indisponível: "+err.Error()
		return r
	}
	if envio == nil || !envio.Ativo() {
		r.status, r.erro = "falha", "O envio de e-mail não está configurado para a empresa."
		return r
	}
	avisos := avisosExtra
	enviar := func(como context.Context, para string, t relatorios.Tabela, externo bool) bool {
		dados, nome, err := t.Codificar(ag.Formato)
		if err != nil {
			avisos = append(avisos, para+": não foi possível montar o arquivo ("+err.Error()+")")
			return false
		}
		if len(dados) > maxAnexoBytes {
			avisos = append(avisos, fmt.Sprintf("%s: o arquivo ficou com %.1f MB (limite %d MB)", para, float64(len(dados))/(1<<20), maxAnexoBytes>>20))
			return false
		}
		lojas, err := s.rotuloLojas(como, loja)
		if err != nil {
			avisos = append(avisos, para+": não foi possível ler a loja do relatório")
			return false
		}
		msg := s.montarEmail(para, ag, t, nome, lojas, externo, agora)
		msg.Anexos = []mail.Anexo{{Nome: nome, Tipo: mimeDe(ag.Formato), Dados: dados}}
		switch e := envio.Enviar(c, msg); {
		case e == nil:
			r.enviados++
			r.arquivo, r.bytes = nome, len(dados)
			return true
		case errors.Is(e, mail.ErrEnderecoSuprimido):
			avisos = append(avisos, para+": o endereço não aceita e-mails da plataforma")
		default:
			avisos = append(avisos, para+": "+e.Error())
		}
		return false
	}
	for _, p := range pessoas {
		t, como := tDono, c
		if p.ID != ag.CriadoPor {
			cu, motivo, err := s.principalDe(c, p.ID)
			if err != nil || motivo != "" {
				avisos = append(avisos, p.Nome+": usuário indisponível, não recebeu")
				continue
			}
			if m, err := s.faltaLoja(cu, ag.Origem, loja); err != nil {
				avisos = append(avisos, p.Nome+": não foi possível conferir a loja, não recebeu")
				continue
			} else if m != "" {
				avisos = append(avisos, p.Nome+" "+m+" e não recebeu")
				continue
			}
			t, err = s.gerarTabela(cu, ag, agora)
			if err != nil {
				if m, ok := dadoOculto(err); ok {
					avisos = append(avisos, p.Nome+" não recebeu: "+m)
				} else if _, ok := semAcesso(err); ok {
					avisos = append(avisos, p.Nome+" não tem permissão para este relatório e não recebeu")
				} else {
					avisos = append(avisos, p.Nome+": não foi possível gerar o relatório")
				}
				continue
			}
			if len(t.Linhas) > maxLinhas {
				avisos = append(avisos, p.Nome+": relatório grande demais para o envio agendado")
				continue
			}
			como = cu
		}
		if enviar(como, p.Email, t, false) {
			r.ids = append(r.ids, p.ID)
		}
	}
	if contador != "" {
		t := tDono
		if perms.PodeVerCustos(c) { // o contador nunca recebe custo, lucro e margem
			p := authctx.Atual(c)
			p.SemCustos = true
			t, err = s.gerarTabela(authctx.With(c, p), ag, agora)
		}
		if m, ok := dadoOculto(err); ok {
			avisos = append(avisos, "contador não recebeu: "+m)
		} else if err != nil {
			avisos = append(avisos, "contador: não foi possível gerar o relatório sem custos")
		} else if enviar(c, contador, t, true) {
			r.contador = true
		}
	}
	switch {
	case len(avisos) == 0:
		r.status = "ok"
	case r.enviados == 0 && !extraOK:
		r.status = "falha"
	default:
		r.status = "parcial"
	}
	r.erro = strings.Join(avisos, "; ")
	return r
}

func mimeDe(formato string) string {
	switch formato {
	case "pdf":
		return "application/pdf"
	case "csv":
		return "text/csv; charset=utf-8"
	}
	return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
}

// destinos devolve os usuários ativos escolhidos (com e-mail) e o e-mail do contador, se marcado (o guardado no agendamento, já conferido).
func (s *Service) destinos(ctx context.Context, ag linhaAg) ([]pessoa, string, error) {
	var out []pessoa
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if len(ag.ids) == 0 {
			return nil
		}
		rows, err := tx.Query(ctx, `SELECT id, nome, email FROM users WHERE ativo AND email <> '' AND id = ANY($1) ORDER BY lower(nome), id`, ag.ids)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[pessoa])
		return err
	})
	contador := ""
	if ag.EnviarContador {
		contador = ag.contadorEmail
	}
	return out, contador, err
}

var frequenciaTexto = map[string]string{"diario": "todo dia", "semanal": "toda semana", "mensal": "todo mês"}

// montarEmail escreve o e-mail do relatório (texto puro e HTML simples, tudo escapado), no modelo do resumo diário. O arquivo vai em anexo.
func (s *Service) montarEmail(para string, ag linhaAg, t relatorios.Tabela, arquivo, lojas string, externo bool, agora time.Time) mail.Msg {
	assunto := fmt.Sprintf("Nitrous · %s (%s)", ag.Nome, br.DataBR(br.DataEm(agora)))
	link := strings.TrimRight(s.appURL, "/") + "/relatorios/agendados"
	linhas := fmt.Sprintf("%d linhas", len(t.Linhas))
	if len(t.Linhas) == 1 {
		linhas = "1 linha"
	}
	intro := fmt.Sprintf("Segue em anexo o relatório «%s» (%s), enviado %s. Agendado por %s.", t.Titulo, linhas, frequenciaTexto[ag.Frequencia], ag.CriadoPorNome)
	if t.Periodo != "" {
		intro += " Período: " + t.Periodo + "."
	}
	if lojas != "" {
		intro += " " + lojas
	}
	switch {
	case t.SemColunas && externo: // o contador não é usuário do sistema: não tem «perfil de acesso»
		intro += " Algumas colunas não foram incluídas no arquivo."
	case t.SemColunas:
		intro += " Algumas colunas não estão disponíveis para o seu perfil de acesso e não foram incluídas no arquivo."
	}
	fim := "O arquivo " + arquivo + " está anexo. Para alterar o horário ou deixar de receber: Relatórios › Agendados."
	var h strings.Builder
	h.WriteString(`<main style="max-width:560px;margin:auto;padding:24px;font-family:Arial,sans-serif;color:#172333"><strong>Nitrous ERP</strong><h1 style="font-size:20px">` +
		html.EscapeString(ag.Nome) + `</h1><p>` + html.EscapeString(intro) + `</p>`)
	h.WriteString(`<p><a style="display:inline-block;background:#156348;color:white;padding:12px 18px;border-radius:8px;text-decoration:none" href="` + html.EscapeString(link) +
		`">Abrir os agendamentos no Nitrous</a></p><p style="color:#5b6877;font-size:12px">` + html.EscapeString(fim) + `</p></main>`)
	return mail.Msg{Aviso: true, Para: para, Assunto: assunto, Corpo: intro + "\n\n" + fim + "\nAbrir no Nitrous: " + link + "\n", HTML: h.String()}
}

// avisarPausa põe o aviso no sino de quem agendou (respeitando a preferência dele) e o deixa registrado no histórico.
func (s *Service) avisarPausa(ctx context.Context, tx pgx.Tx, ag linhaAg, motivo string, execID uuid.UUID) error {
	// Sem conferir a permissão: o aviso existe justamente porque quem agendou perdeu o acesso ao relatório.
	_, err := notificacoes.GravarAvisoTx(ctx, tx, notificacoes.NovoAviso{UserID: ag.CriadoPor, EventoID: execID, Tipo: notificacoes.RelatorioAgendado,
		Titulo: "Envio agendado pausado: " + ag.Nome, Texto: motivo + " Reative em Relatórios › Agendados após a correção.", Link: "/relatorios/agendados", SemPermissao: true})
	return err
}
