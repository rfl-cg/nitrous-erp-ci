package notas

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// Consulta agendada das notas de compras (X-05c): a API consulta sozinha a distribuição de DF-e, pelo mesmo
// caminho da consulta manual (consultarCompras): o NSU, o intervalo de 1 h e a reserva durável são os mesmos.
// A SEFAZ conta o consumo por (ambiente, CNPJ) e lojas.cnpj não é único (nem entre empresas): só consulta a loja dona do CNPJ, isto é, a com
// A1 válido desse CNPJ, e só se for a única; com mais de uma dona ninguém consulta (bloqueioConsulta).
const (
	// Cada resposta traz até 50 documentos; o que passar de 10 respostas por CNPJ fica para a rodada seguinte.
	maxConsultasPorLoja = 10
	atrasoInicialDFe    = 30 * time.Second
	// Primeiro número do par de pg_try_advisory_lock; o segundo é o hash de "ambiente:CNPJ".
	travaDFe = 5011
)

// RodadaConsulta resume uma rodada da consulta agendada.
type RodadaConsulta struct {
	Elegiveis     int // lojas com consulta automática ligada e A1 válido
	Esperando     int // ainda dentro do intervalo mínimo da SEFAZ (ou consultadas por outro lado entre a lista e a vez)
	Ocupadas      int // outra instância está consultando o CNPJ agora
	Bloqueadas    int // CNPJ com mais de uma loja dona (A1 válido do mesmo CNPJ): ninguém consulta
	Consultadas   int
	ComErro       int // lojas cuja consulta falhou (inclui Recusadas, Limitadas e Indisponiveis)
	Recusadas     int // subconjunto de ComErro: recusa operacional (config da loja, certificado, rejeição da SEFAZ); aviso, não incidente
	Limitadas     int // subconjunto de ComErro: a SEFAZ limitou o consumo (cStat 656); só aparece no resultado da loja, a espera de 1 h já vale
	Indisponiveis int // subconjunto de ComErro: a SEFAZ não respondeu ou está fora do ar (timeout, TLS, 5xx, cStat 108/109)
	Documentos    int
	// IndispRepetidas: das Indisponiveis, as lojas cujo resultado da rodada anterior (gravado no banco) também foi de SEFAZ indisponível.
	IndispRepetidas int
	Cienciadas      int // notas em resumo que a ciência automática (FIS-04) manifestou nesta rodada
	falhaRodada     error
}

// ErroCheckIn é o que o check-in do cron leva: nil quando a rodada foi saudável.
func (r RodadaConsulta) ErroCheckIn() error { return r.erroCheckIn() }

func (r RodadaConsulta) erroCheckIn() error {
	if r.falhaRodada != nil {
		return r.falhaRodada
	}
	// Lojas que não precisaram ou não puderam ser consultadas ficam fora do check-in; recusa operacional (certificado, CNPJ, rejeição)
	// fica no registro da loja, no log e no aviso diário, e não derruba o cron.
	tentativas := r.Elegiveis - r.Esperando - r.Ocupadas - r.Bloqueadas - r.Recusadas - r.Limitadas
	if tentativas <= 0 {
		return nil
	}
	reais := r.ComErro - r.Recusadas - r.Limitadas - r.Indisponiveis
	if reais+r.Indisponiveis != tentativas {
		return nil
	}
	if reais > 0 {
		return errors.New("todas as lojas consultadas na rodada da SEFAZ falharam")
	}
	// SEFAZ fora do ar não é defeito nosso, mas dura demais é: se toda loja tentada já estava indisponível na rodada anterior (estado
	// gravado no banco, vale entre reinícios e réplicas), o monitor avisa.
	if r.IndispRepetidas == r.Indisponiveis {
		return errors.New("a SEFAZ ficou indisponível para todas as lojas em rodadas seguidas")
	}
	return nil
}

// Códigos de apperr que marcam a falha da consulta (sem eles o erro é tratado como real: banco, servidor mal configurado, pânico).
const (
	CodigoSemChaveFiscal  = "fiscal-chave-ausente" // NITROUS_FISCAL_KEY ausente: erro do servidor, nunca silenciado
	codigoDFeRecusa       = "dfe-recusa"           // config da loja, certificado ou rejeição da SEFAZ
	codigoDFeEspera       = "dfe-espera"           // a SEFAZ limitou o consumo (cStat 656): esperar a hora de back-off
	codigoDFeIndisponivel = "dfe-indisponivel"     // SEFAZ sem resposta ou fora do ar
)

func comCodigo(err error, codigo string) error {
	e, ok := apperr.As(err)
	if !ok || e.Code != "" {
		return err
	}
	c := *e
	c.Code = codigo
	return &c
}

func codigoDe(err error) string {
	if e, ok := apperr.As(err); ok {
		return e.Code
	}
	return ""
}

// IniciarConsultaAgendada liga a consulta automática: a primeira rodada sai pouco depois da subida e as seguintes a cada intervalo.
// Intervalo zero desliga. Pode rodar em mais de um processo (rollback, deploy sem downtime): cada CNPJ tem trava no Postgres.
func (s *Service) IniciarConsultaAgendada(ctx context.Context, intervalo time.Duration) <-chan struct{} {
	pronto := make(chan struct{})
	s.intervaloDFe.Store(int64(intervalo / time.Minute))
	if intervalo <= 0 {
		slog.InfoContext(ctx, "dfe: consulta automática das notas de compras desligada (NITROUS_DFE_INTERVALO_MIN=0)")
		close(pronto)
		return pronto
	}
	slog.InfoContext(ctx, "dfe: consulta automática das notas de compras ligada", "intervalo", intervalo.String())
	return jobs.Periodica(ctx, jobs.Rotina{Rotulo: "dfe: consulta agendada", Monitor: observ.MonitorIntervalo("sefaz-consulta-agendada", intervalo, 15, 60), AtrasoInicial: min(atrasoInicialDFe, intervalo), Intervalo: intervalo, ErroJaRegistrado: true}, func(ctx context.Context) error {
		s.ConciliarSVC(ctx) // svc-55: as tentativas normais substituídas sem conclusão
		return s.ConsultarComprasAgendado(ctx).erroCheckIn()
	})
}

// ConsultarComprasAgendado faz uma rodada em todas as lojas elegíveis, um CNPJ de cada vez. O erro de um não para os outros.
func (s *Service) ConsultarComprasAgendado(ctx context.Context) RodadaConsulta {
	return s.rodadaConsulta(ctx, uuid.Nil)
}

// rodadaConsulta: com soLoja preenchido, só essa loja entra (a mesma regra de elegibilidade).
func (s *Service) rodadaConsulta(ctx context.Context, soLoja uuid.UUID) RodadaConsulta {
	var r RodadaConsulta
	lojas, err := s.lojasParaConsultar(ctx, soLoja)
	if err != nil {
		r.falhaRodada = err
		observ.Falha(ctx, "sefaz.listar_lojas_agendadas", err)
		slog.ErrorContext(ctx, "dfe: não foi possível listar as lojas", "err", err)
		return r
	}
	r.Elegiveis = len(lojas)
	agora := time.Now()
	for _, l := range lojas {
		if ctx.Err() != nil {
			break
		}
		if l.donas > 1 {
			r.Bloqueadas++
			continue
		}
		if l.proxima.After(agora) {
			r.Esperando++
			s.cienciaAutomatica(ctx, l, &r)
			continue
		}
		if !s.consultarLojaAgendada(ctx, l, &r) {
			s.cienciaAutomatica(ctx, l, &r)
		}
	}
	if r.Consultadas > 0 || r.ComErro > 0 || r.Ocupadas > 0 || r.Bloqueadas > 0 {
		slog.InfoContext(ctx, "dfe: rodada da consulta automática", "elegiveis", r.Elegiveis, "consultadas", r.Consultadas, "esperando", r.Esperando, "ocupadas", r.Ocupadas, "bloqueadas_cnpj_duplicado", r.Bloqueadas, "com_erro", r.ComErro, "documentos", r.Documentos)
	}
	return r
}

type lojaDFe struct {
	tenant, loja uuid.UUID
	chave        string // "ambiente:CNPJ", a mesma do cursor em distribuicao_estado
	donas        int    // lojas donas desse (ambiente, CNPJ): mais de uma e ninguém consulta
	proxima      time.Time
}

func principalAgendador(l lojaDFe) authctx.Principal {
	return authctx.Principal{TenantID: l.tenant, LojaID: l.loja, Nome: "Consulta automática de notas de compras", Tipo: "sistema", Canal: "agendador", Perms: []string{"fiscal.compras.importar"}}
}

// lojasParaConsultar lista, de todas as empresas, as lojas donas do próprio CNPJ (A1 válido desse CNPJ) com consulta automática ligada
// (o emissor simulado não usa certificado). A leitura entre empresas é a função app_dfe_lojas_agendadas (0040): o papel nitrous_sys
// não lê as tabelas. A que ficou mais tempo sem rodada vem primeiro.
func (s *Service) lojasParaConsultar(ctx context.Context, soLoja uuid.UUID) ([]lojaDFe, error) {
	var filtro any
	if soLoja != uuid.Nil {
		filtro = soLoja
	}
	rows, err := s.db.Sys.Query(ctx, `SELECT o_tenant, o_loja, o_cnpj, o_ambiente, o_proxima, o_donas FROM app_dfe_lojas_agendadas($1, $2::uuid)`, s.configEmissao().Simulado, filtro)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []lojaDFe
	for rows.Next() {
		var l lojaDFe
		var cnpj string
		var amb int
		var proxima *time.Time
		if err := rows.Scan(&l.tenant, &l.loja, &cnpj, &amb, &proxima, &l.donas); err != nil {
			return nil, err
		}
		l.chave = strconv.Itoa(amb) + ":" + br.Doc(cnpj)
		if proxima != nil {
			l.proxima = *proxima // o maior entre as lojas desse (ambiente, CNPJ)
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// Mensagens fixas: não dizem qual loja nem de qual empresa é o outro cadastro.
const (
	msgCNPJDuplicado    = "Este CNPJ está configurado em mais de uma loja com certificado: a consulta à SEFAZ fica desativada até que reste apenas uma."
	msgCertificadoOutro = "O certificado A1 desta loja não é do CNPJ da loja. Envie o certificado do CNPJ da loja em Fiscal › Certificado digital."
)

// bloqueioConsulta diz por que a loja não pode consultar a SEFAZ (vazio: pode), antes de qualquer reserva. Duas regras:
// o A1 tem de ser do CNPJ da loja (senão a consulta gastaria a cota do CNPJ de outro cadastro) e o (ambiente, CNPJ) tem de ter uma
// dona só, em qualquer empresa. A função app_dfe_donas (0040) devolve quantas outras donas há, se esta loja é dona e a
// reserva mais recente gravada na chave (ambiente:CNPJ) por outra loja.
func (s *Service) bloqueioConsulta(ctx context.Context, tx pgx.Tx, loja uuid.UUID, ambiente int, cnpj string) (msg string, duplicado bool, err error) {
	simulado := s.configEmissao().Simulado
	cnpj = br.Doc(cnpj)
	if cnpj == "" {
		return "Informe o CNPJ da loja em Fiscal › Impostos e certificado › Configurações.", false, nil
	}
	if !simulado {
		var doc string
		switch err = tx.QueryRow(ctx, `SELECT upper(documento) FROM fiscal_certificados WHERE loja_id = $1`, loja).Scan(&doc); {
		case errors.Is(err, pgx.ErrNoRows):
			return "", false, nil // sem certificado: o emissor explica
		case err != nil:
			return "", false, err
		case !mesmaRaizCNPJ(doc, cnpj):
			return msgCertificadoOutro, false, nil
		}
	}
	if simulado {
		return "", false, nil // nada vai à SEFAZ: CNPJ repetido não importa
	}
	// Chegou aqui com o A1 do CNPJ, então nada vaza: a loja precisa ser a dona (ativa), as outras não podem existir, e uma consulta recente
	// de qualquer loja desse CNPJ (a dona anterior, por exemplo) vale o intervalo para todas.
	var outras int
	var propria bool
	var proxima *time.Time
	if err = s.db.Sys.QueryRow(ctx, `SELECT o_outras, o_propria, o_proxima FROM app_dfe_donas($1, $2, $3)`, ambiente, cnpj, loja).Scan(&outras, &propria, &proxima); err != nil {
		return "", false, err
	}
	if outras > 0 {
		return msgCNPJDuplicado, true, nil
	}
	if !propria {
		return msgCertificadoOutro, false, nil
	}
	if proxima != nil && proxima.After(time.Now()) {
		return "Aguarde até " + proxima.In(brt).Format("15:04:05") + " para consultar novamente.", true, nil
	}
	return "", false, nil
}

// travarConsulta pega a trava de sessão do Postgres que impede duas consultas do mesmo (ambiente, CNPJ) ao mesmo tempo, em qualquer
// processo. A trava morre junto com a conexão, então um processo que cai não deixa o CNPJ preso.
func (s *Service) travarConsulta(ctx context.Context, chave string) (func(), bool, error) {
	conn, err := s.db.Sys.Acquire(ctx)
	if err != nil {
		return nil, false, err
	}
	var ok bool
	if err = conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1::int, hashtext($2))`, travaDFe, chave).Scan(&ok); err != nil || !ok {
		conn.Release()
		return nil, false, err
	}
	return func() {
		if _, err := conn.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock($1::int, hashtext($2))`, travaDFe, chave); err != nil {
			_ = conn.Hijack().Close(context.WithoutCancel(ctx)) // fechar a sessão solta a trava
			return
		}
		conn.Release()
	}, true, nil
}

// consultarLojaAgendada devolve true quando a consulta da loja falhou nesta rodada (a ciência automática não insiste na SEFAZ).
func (s *Service) consultarLojaAgendada(ctx context.Context, l lojaDFe, r *RodadaConsulta) (falhou bool) {
	pctx := authctx.With(ctx, principalAgendador(l))
	defer jobs.Proteger(pctx, "dfe: falha inesperada na consulta automática", func(any) { r.ComErro++; falhou = true }, "loja_detalhe", l.loja)
	liberar, ok, err := s.travarConsulta(ctx, l.chave)
	if err != nil {
		if ctx.Err() == nil {
			r.ComErro++
			observ.Falha(pctx, "sefaz.trava_consulta", err)
			slog.ErrorContext(ctx, "dfe: trava do CNPJ", "loja_detalhe", l.loja, "err", err)
			return true
		}
		return false
	}
	if !ok {
		r.Ocupadas++
		return false
	}
	defer liberar()
	anteriorIndisponivel := s.resultadoAnteriorIndisponivel(pctx, l.loja)
	var consultas, docs int
	var falha error
	for consultas < maxConsultasPorLoja {
		// API parando no meio da fila: o que falta fica para a próxima rodada, sem consulta nem erro de mentira.
		if ctx.Err() != nil {
			break
		}
		res, err := s.consultarCompras(pctx)
		if res.emEspera || (err != nil && !res.reservada && ctx.Err() != nil) {
			// em espera, ou a API parou antes de reservar a consulta (o erro é da parada, não da SEFAZ)
			break
		}
		consultas++
		if err != nil {
			falha = err
			break
		}
		docs += res.Documentos
		// Com mais documentos a esperar (ultNSU < maxNSU) a consulta libera a próxima na hora; senão, só daqui a uma hora.
		if res.Proxima.After(time.Now()) {
			break
		}
	}
	if consultas == 0 {
		if ctx.Err() == nil {
			r.Esperando++
		}
		return false
	}
	r.Consultadas++
	r.Documentos += docs
	if falha != nil {
		falhou = true
		r.ComErro++
		switch codigoDe(falha) {
		case codigoDFeRecusa:
			r.Recusadas++
			slog.WarnContext(ctx, "dfe: consulta automática recusada", "tenant", l.tenant, "loja_detalhe", l.loja, "motivo", textoErro(falha))
			s.avisarRecusaUmaVezPorDia(pctx, l, falha)
		case codigoDFeEspera:
			r.Limitadas++
			slog.WarnContext(ctx, "dfe: SEFAZ limitou o consumo na consulta automática", "tenant", l.tenant, "loja_detalhe", l.loja, "motivo", textoErro(falha))
		case codigoDFeIndisponivel:
			r.Indisponiveis++
			if anteriorIndisponivel {
				r.IndispRepetidas++
			}
			slog.WarnContext(ctx, "dfe: SEFAZ indisponível na consulta automática", "tenant", l.tenant, "loja_detalhe", l.loja, "motivo", textoErro(falha))
		default:
			observ.Falha(pctx, "sefaz.consulta_agendada", falha)
		}
	}
	if err := s.registrarConsultaAgendada(context.WithoutCancel(pctx), l.loja, resultadoConsulta(docs, falha), map[string]any{"consultas": consultas, "documentos": docs, "erro": textoErro(falha)}, falha); err != nil {
		r.falhaRodada = err
		observ.Falha(pctx, "sefaz.registrar_consulta", err)
		slog.ErrorContext(ctx, "dfe: não foi possível registrar a rodada", "loja_detalhe", l.loja, "err", err)
	}
	return falhou
}

// avisarRecusaUmaVezPorDia leva ao Sentry, em nível warning e uma vez por dia por loja, a recusa que o operador precisa resolver
// (certificado vencido ou de outro CNPJ, CNPJ em branco...). O texto para o usuário já está no resultado da loja (Notas de compras).
func (s *Service) avisarRecusaUmaVezPorDia(ctx context.Context, l lojaDFe, falha error) {
	dia := time.Now().In(brt).Format("2006-01-02")
	chave := l.loja.String() + ":" + codigoDFeRecusa
	if anterior, ok := s.avisoDFe.Load(chave); ok && anterior == dia {
		return
	}
	s.avisoDFe.Store(chave, dia)
	observ.Aviso(ctx, "sefaz.consulta_agendada.recusa", codigoDFeRecusa, falha)
}

func textoErro(falha error) any {
	if falha == nil {
		return nil
	}
	msg := falha.Error()
	if e, ok := apperr.As(falha); ok {
		msg = e.Msg
	}
	return texto.Reticencias(msg, 201) // até 200 runas e o «…»
}

// prefixoIndisponivel abre o resultado gravado da loja quando a SEFAZ não respondeu: é por ele que a rodada seguinte sabe que a
// indisponibilidade já vinha da anterior (persistido, sobrevive a reinício e a réplicas).
const prefixoIndisponivel = "Erro: SEFAZ indisponível. "

// resultadoAnteriorIndisponivel lê o resultado gravado da última rodada desta loja (antes de ele ser sobrescrito).
func (s *Service) resultadoAnteriorIndisponivel(ctx context.Context, loja uuid.UUID) bool {
	var res string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT coalesce(consulta_auto_resultado,'') FROM fiscal_lojas WHERE loja_id = $1`, loja).Scan(&res)
	})
	return err == nil && strings.HasPrefix(res, prefixoIndisponivel)
}

func resultadoConsulta(docs int, falha error) string {
	if falha != nil {
		if codigoDe(falha) == codigoDFeIndisponivel {
			return prefixoIndisponivel + textoErro(falha).(string)
		}
		return "Erro: " + textoErro(falha).(string)
	}
	switch {
	case docs == 1:
		return "1 documento novo"
	case docs > 1:
		return fmt.Sprintf("%d documentos novos", docs)
	}
	return "Nenhum documento novo"
}

// registrarConsultaAgendada guarda o resultado na loja e, com dados, na auditoria. Só números e a mensagem do erro: nada de certificado, senha ou XML.
// A mesma transação conta as falhas seguidas e grava o aviso do sino (FIS-04): consulta_auto_falhas zera no sucesso.
func (s *Service) registrarConsultaAgendada(ctx context.Context, loja uuid.UUID, resultado string, dados map[string]any, falha error) error {
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		var falhas int
		var avisada *time.Time
		if err := tx.QueryRow(ctx, `UPDATE fiscal_lojas SET consulta_auto_em = now(), consulta_auto_resultado = $2,
				consulta_auto_falhas = CASE WHEN $3 THEN consulta_auto_falhas + 1 ELSE 0 END WHERE loja_id = $1
			RETURNING consulta_auto_falhas, consulta_auto_avisada_em`, loja, resultado, falha != nil).Scan(&falhas, &avisada); err != nil {
			return err
		}
		if err := s.avisarConsulta(ctx, tx, loja, falha, falhas, avisada); err != nil {
			return err
		}
		if dados == nil {
			return nil
		}
		if dados["erro"] == nil {
			delete(dados, "erro")
		}
		return audit.Log(ctx, tx, "fiscal_loja", loja, "consulta_dfe_automatica", dados)
	})
}

// ConsultaAutomatica é o que a tela de notas de compras mostra da consulta automática da loja.
type ConsultaAutomatica struct {
	Ativa        bool       `json:"ativa" doc:"Consulta automática ativada nesta loja"`
	CienciaAuto  bool       `json:"ciencia_automatica" doc:"A consulta automática manifesta automaticamente a ciência da operação (210210) das notas recebidas apenas em resumo (desativado por padrão; ative em Fiscal › Impostos e certificado › Configurações)"`
	Falhas       int        `json:"falhas_seguidas" doc:"Rodadas seguidas da consulta automática com falha; a terceira avisa no sino"`
	IntervaloMin int        `json:"intervalo_min" doc:"Intervalo, em minutos, entre as consultas do servidor; 0 quando o servidor não consulta automaticamente"`
	UltimaEm     *time.Time `json:"ultima_em" doc:"Quando a consulta automática rodou pela última vez nesta loja"`
	Resultado    string     `json:"resultado" doc:"O que a última consulta automática encontrou ou o erro que teve"`
	ProximaEm    *time.Time `json:"proxima_em" doc:"A SEFAZ volta a atender a partir deste horário"`
	Bloqueio     string     `json:"bloqueio" doc:"Por que a consulta à SEFAZ está desativada nesta loja (certificado de outro CNPJ ou CNPJ em mais de uma loja); vazio quando pode consultar"`
}

func (s *Service) ConsultaAutomaticaCompras(ctx context.Context) (ConsultaAutomatica, error) {
	var out ConsultaAutomatica
	if err := perms.Require(ctx, "fiscal.compras.ver|fiscal.compras.importar"); err != nil {
		return out, err
	}
	loja := authctx.Atual(ctx).LojaID
	out.IntervaloMin = int(s.intervaloDFe.Load())
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := garantirFiscalLoja(ctx, tx, loja); err != nil {
			return err
		}
		var cnpj string
		var amb int
		var raw []byte
		if err := tx.QueryRow(ctx, `SELECT f.consulta_automatica, f.ciencia_automatica, f.consulta_auto_falhas, f.consulta_auto_em, f.consulta_auto_resultado, coalesce(l.cnpj,''), f.nfe_ambiente::int, f.distribuicao_estado
			FROM fiscal_lojas f JOIN lojas l ON l.id = f.loja_id WHERE f.loja_id = $1`, loja).Scan(&out.Ativa, &out.CienciaAuto, &out.Falhas, &out.UltimaEm, &out.Resultado, &cnpj, &amb, &raw); err != nil {
			return err
		}
		var estados map[string]EstadoDistribuicao
		if json.Unmarshal(raw, &estados) == nil {
			if p := estados[strconv.Itoa(amb)+":"+br.Doc(cnpj)].Proxima; p.After(time.Now()) {
				out.ProximaEm = &p
			}
		}
		if cnpj == "" {
			return nil
		}
		var err error
		out.Bloqueio, _, err = s.bloqueioConsulta(ctx, tx, loja, amb, cnpj)
		return err
	})
	return out, err
}

// RodarConsultaAutomatica executa na hora a rodada agendada só para a loja atual. Existe para os testes de ponta a ponta,
// que não podem esperar o intervalo; só funciona com o emissor simulado, que nunca liga em produção.
func (s *Service) RodarConsultaAutomatica(ctx context.Context) (ConsultaAutomatica, error) {
	if err := perms.Require(ctx, "fiscal.compras.importar"); err != nil {
		return ConsultaAutomatica{}, err
	}
	if !s.configEmissao().Simulado {
		return ConsultaAutomatica{}, apperr.NotFound("Recurso")
	}
	s.rodadaConsulta(ctx, authctx.Atual(ctx).LojaID)
	return s.ConsultaAutomaticaCompras(ctx)
}

// mesmaRaizCNPJ: o A1 da matriz vale para as filiais (mesma raiz, 8 primeiros caracteres), como na pré-checagem da homologação (X-08a).
// Certificado sem CNPJ no titular nunca vale.
func mesmaRaizCNPJ(doc, cnpj string) bool {
	doc, cnpj = strings.ToUpper(br.Doc(doc)), strings.ToUpper(br.Doc(cnpj))
	return len(doc) >= 8 && len(cnpj) >= 8 && doc[:8] == cnpj[:8]
}
