package contabilidade

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"nitrous/api/internal/contabilidade/sped"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/fechamento"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	pmail "nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// ---------- Carteira ----------

type ContadorEmpresaCarteira struct {
	TenantID          uuid.UUID  `json:"tenant_id"`
	Empresa           string     `json:"empresa"`
	CNPJ              string     `json:"cnpj"`
	Regime            string     `json:"regime" doc:"Simples Nacional, Simples (excesso de sublimite), Lucro Presumido/Real ou vazio quando a loja não tem dados fiscais"`
	Escopos           []string   `json:"escopos"`
	AceitoEm          *time.Time `json:"aceito_em"`
	NotasSaida        int        `json:"notas_saida"`
	NotasEntrada      int        `json:"notas_entrada"`
	XMLStatus         string     `json:"xml_status" enum:"pendente,pronto,sem_notas"`
	SpedICMSStatus    string     `json:"sped_icms_status" enum:"pendente,gerado,bloqueado"`
	PendenciasAbertas int        `json:"pendencias_abertas"`
	PeriodoFechado    bool       `json:"periodo_fechado"`
	AtualizadoEm      *time.Time `json:"atualizado_em"`
}

type ContadorCarteira struct {
	Competencia string                    `json:"competencia" doc:"AAAA-MM"`
	Empresas    []ContadorEmpresaCarteira `json:"empresas"`
}

func regimeDe(crt int16) string {
	switch crt {
	case 1:
		return "Simples Nacional"
	case 2:
		return "Simples (excesso de sublimite)"
	case 3:
		return "Lucro Presumido ou Real"
	}
	return ""
}

// mesDe lê "AAAA-MM" (vazio = mês anterior ao de hoje, o que o contador fecha) e devolve o primeiro dia.
func (s *Service) mesDe(v string) (time.Time, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		h := s.Now().In(br.Fuso)
		return br.InicioMes(h).AddDate(0, -1, 0), nil
	}
	t, err := time.ParseInLocation("2006-01", v, br.Fuso)
	if err != nil {
		return t, apperr.Invalid(map[string]string{"competencia": "Use AAAA-MM."})
	}
	return t, nil
}

// Carteira lista as empresas que ligaram este contador (vínculo conectado) com o andamento do mês. Só o vínculo decide: a função
// contab_carteira devolve apenas as colunas combinadas, e o resumo de cada empresa é atualizado dentro dela (nunca o contrário).
func (s *Service) ContadorCarteira(ctx context.Context, competencia string) (ContadorCarteira, error) {
	p, err := contador(ctx)
	if err != nil {
		return ContadorCarteira{}, err
	}
	mes, err := s.mesDe(competencia)
	if err != nil {
		return ContadorCarteira{}, err
	}
	empresas, err := s.lerCarteira(ctx, p.ContadorID, mes)
	if err != nil {
		return ContadorCarteira{}, err
	}
	// Resumo velho (ou ainda inexistente) é refeito pela própria empresa, na sessão dela: a carteira nunca varre dados de empresa.
	for i, e := range empresas {
		if e.AtualizadoEm == nil || s.Now().Sub(*e.AtualizadoEm) > 5*time.Minute {
			if err := s.AtualizarResumoEmpresa(ctx, p.ContadorID, e.TenantID, mes); err != nil {
				slog.ErrorContext(ctx, "contabilidade: atualizar resumo", "err", err)
				continue
			}
			novas, err := s.lerCarteira(ctx, p.ContadorID, mes)
			if err == nil && i < len(novas) && novas[i].TenantID == e.TenantID {
				empresas[i] = novas[i]
			}
		}
	}
	return ContadorCarteira{Competencia: mes.Format("2006-01"), Empresas: empresas}, nil
}

func (s *Service) lerCarteira(ctx context.Context, contadorID uuid.UUID, mes time.Time) ([]ContadorEmpresaCarteira, error) {
	rows, err := s.db.Sys.Query(ctx, `SELECT tenant_id, empresa, cnpj, regime, escopos, aceito_em, notas_saida, notas_entrada, xml_status, sped_icms_status, pendencias_abertas, periodo_fechado, atualizado_em
		FROM contab_carteira($1, $2::date)`, contadorID, mes.Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ContadorEmpresaCarteira, error) {
		var e ContadorEmpresaCarteira
		var crt int16
		err := r.Scan(&e.TenantID, &e.Empresa, &e.CNPJ, &crt, &e.Escopos, &e.AceitoEm, &e.NotasSaida, &e.NotasEntrada, &e.XMLStatus, &e.SpedICMSStatus, &e.PendenciasAbertas, &e.PeriodoFechado, &e.AtualizadoEm)
		e.Regime = regimeDe(crt)
		if e.Escopos == nil {
			e.Escopos = []string{}
		}
		return e, err
	})
	if out == nil {
		out = []ContadorEmpresaCarteira{}
	}
	return out, err
}

// AtualizarResumoEmpresa recalcula o resumo da competência DENTRO da empresa (vínculo conferido antes por contab_acesso).
func (s *Service) AtualizarResumoEmpresa(ctx context.Context, contadorID, tenantID uuid.UUID, mes time.Time) error {
	var vid uuid.UUID
	var escopos []string
	var lojas []uuid.UUID
	var empresa string
	if err := s.db.Sys.QueryRow(ctx, `SELECT vinculo_id, escopos, lojas, empresa FROM contab_acesso($1, $2)`, contadorID, tenantID).Scan(&vid, &escopos, &lojas, &empresa); err != nil {
		return apperr.Forbidden("Sem acesso a esta empresa.")
	}
	ctxT := authctx.With(ctx, authctx.Principal{Tipo: "contador", Canal: "portal", ContadorID: contadorID, TenantID: tenantID, TodasLojas: true})
	return s.db.Tx(ctxT, func(tx pgx.Tx) error { return atualizarResumo(ctxT, tx, mes) })
}

// atualizarResumo grava contab_competencias da empresa da transação.
func atualizarResumo(ctx context.Context, tx pgx.Tx, mes time.Time) error {
	ini, fim := mes.Format("2006-01-02"), mes.AddDate(0, 1, 0).Format("2006-01-02")
	var saida, entrada int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM notas_fiscais WHERE deleted_at IS NULL AND ambiente = 1 AND status IN ('autorizada','cancelada')
		AND emissao >= $1::date AND emissao < $2::date`, ini, fim).Scan(&saida); err != nil {
		return err
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM notas_compras WHERE deleted_at IS NULL AND emissao >= $1::date AND emissao < $2::date`, ini, fim).Scan(&entrada); err != nil {
		return err
	}
	xml := "pendente"
	if saida+entrada == 0 {
		xml = "sem_notas"
	} else {
		var pronto bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pacotes_contador WHERE status = 'pronto' AND to_char(mes, 'YYYY-MM') = $1)`, mes.Format("2006-01")).Scan(&pronto); err != nil {
			return err
		}
		if pronto {
			xml = "pronto"
		}
	}
	sped, bloq := "pendente", 0
	if n, gerado, achou, err := bloqueantesVivos(ctx, tx, "sped_icms_ipi", mes); err != nil {
		return err
	} else if achou {
		bloq = n
		sped = "gerado"
		if n > 0 || !gerado {
			sped = "bloqueado"
		}
	}
	fechado, err := periodoFechado(ctx, tx, br.FimMes(mes))
	if err != nil {
		return err
	}
	var manuais int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM contab_pendencias WHERE competencia = $1::date AND status <> 'resolvida'`, ini).Scan(&manuais); err != nil {
		return err
	}
	bloq += manuais // a carteira mostra os dois: bloqueios do SPED e pendências abertas com a empresa
	_, err = tx.Exec(ctx, `INSERT INTO contab_competencias (tenant_id, competencia, notas_saida, notas_entrada, xml_status, sped_icms_status, pendencias_abertas, periodo_fechado, atualizado_em)
		VALUES (app_tenant(), $1::date, $2, $3, $4, $5, $6, $7, now())
		ON CONFLICT (tenant_id, competencia) DO UPDATE SET notas_saida = EXCLUDED.notas_saida, notas_entrada = EXCLUDED.notas_entrada, xml_status = EXCLUDED.xml_status,
			sped_icms_status = EXCLUDED.sped_icms_status, pendencias_abertas = EXCLUDED.pendencias_abertas, periodo_fechado = EXCLUDED.periodo_fechado, atualizado_em = now()`,
		ini, saida, entrada, xml, sped, bloq, fechado)
	return err
}

// periodoFechado: as quatro áreas fechadas até o último dia do mês.
func periodoFechado(ctx context.Context, tx pgx.Tx, ultimo time.Time) (bool, error) {
	for _, a := range fechamento.Areas() {
		ate, err := fechamento.BloqueadoAte(ctx, tx, a)
		if err != nil {
			return false, err
		}
		if ate == "" || ate < ultimo.Format("2006-01-02") {
			return false, nil
		}
	}
	return true, nil
}

// ---------- Sessão de empresa ----------

type ContadorSessaoEmpresa struct {
	AccessToken string    `json:"access_token" doc:"Token da empresa (prefixo nct_), vale 15 minutos; o vínculo é conferido a cada requisição. Serve também de Bearer no MCP"`
	ExpiresIn   int       `json:"expires_in"`
	TenantID    uuid.UUID `json:"tenant_id"`
	Empresa     string    `json:"empresa"`
	Escopos     []string  `json:"escopos"`
}

// AbrirEmpresa troca o token da conta por um token curto de UMA empresa. Só com vínculo conectado; fica na auditoria da empresa.
func (s *Service) AbrirEmpresa(ctx context.Context, tenantID uuid.UUID) (ContadorSessaoEmpresa, error) {
	p, err := contador(ctx)
	if err != nil {
		return ContadorSessaoEmpresa{}, err
	}
	// só o token da CONTA (8 h) abre empresa: com o token curto de uma empresa o contador renovaria a sessão sem fim
	if p.TenantID != uuid.Nil {
		return ContadorSessaoEmpresa{}, apperr.Forbidden("Abra a empresa com o token da conta do contador, não com o de outra empresa.")
	}
	var vid uuid.UUID
	var escopos []string
	var lojas []uuid.UUID
	var empresa string
	err = s.db.Sys.QueryRow(ctx, `SELECT vinculo_id, escopos, lojas, empresa FROM contab_acesso($1, $2)`, p.ContadorID, tenantID).Scan(&vid, &escopos, &lojas, &empresa)
	if errors.Is(err, pgx.ErrNoRows) {
		return ContadorSessaoEmpresa{}, apperr.Forbidden("Esta empresa não está na sua carteira.")
	}
	if err != nil {
		return ContadorSessaoEmpresa{}, err
	}
	var versao int
	if err := s.db.Sys.QueryRow(ctx, `SELECT sessao_versao FROM contador_contas WHERE id = $1`, p.ContadorID).Scan(&versao); err != nil {
		return ContadorSessaoEmpresa{}, err
	}
	t, err := s.assinar(ctdClaims{Tipo: "empresa", Tid: tenantID.String(), SV: versao, RegisteredClaims: jwt.RegisteredClaims{Subject: p.ContadorID.String(),
		IssuedAt: jwt.NewNumericDate(s.Now()), ExpiresAt: jwt.NewNumericDate(s.Now().Add(empresaTTL)), ID: sorteio(8)}})
	if err != nil {
		return ContadorSessaoEmpresa{}, err
	}
	ctxT := authctx.With(ctx, authctx.Principal{Tipo: "contador", Canal: "portal", ContadorID: p.ContadorID, TenantID: tenantID, Nome: p.Nome})
	if err := s.db.Tx(ctxT, func(tx pgx.Tx) error { return audit.Log(ctx, tx, "contab_vinculo", vid, "sessao_aberta", nil) }); err != nil {
		slog.ErrorContext(ctx, "contabilidade: auditar a sessão", "err", err)
	}
	if escopos == nil {
		escopos = []string{}
	}
	return ContadorSessaoEmpresa{AccessToken: PrefixoToken + t, ExpiresIn: int(empresaTTL.Seconds()), TenantID: tenantID, Empresa: empresa, Escopos: escopos}, nil
}

// ---------- Resumo da empresa ----------

type ContadorResumoEmpresa struct {
	Empresa      string               `json:"empresa"`
	Competencia  string               `json:"competencia"`
	Lojas        []ContadorLojaResumo `json:"lojas"`
	NotasSaida   int                  `json:"notas_saida"`
	NotasEntrada int                  `json:"notas_entrada"`
	XMLStatus    string               `json:"xml_status"`
	SpedStatus   string               `json:"sped_icms_status"`
	Fechado      bool                 `json:"periodo_fechado"`
	FechadoAte   map[string]string    `json:"fechado_ate" doc:"Por área (vendas, compras, financeiro, estoque); vazio: aberta"`
	Escopos      []string             `json:"escopos"`
	Geracoes     []ContabGeracao      `json:"geracoes" doc:"Últimos arquivos gerados na competência"`
}

type ContadorLojaResumo struct {
	ID            uuid.UUID `json:"id"`
	Nome          string    `json:"nome"`
	CNPJ          string    `json:"cnpj"`
	IE            string    `json:"ie"`
	UF            string    `json:"uf"`
	Regime        string    `json:"regime"`
	EFDDispensada bool      `json:"efd_dispensada" doc:"Simples Nacional dispensado da EFD ICMS/IPI (a geração do SPED é recusada)"`
	EFDDifalST    bool      `json:"efd_difal_st" doc:"A loja gera na EFD a apuração da ST (E200) e do DIFAL (E300): o pedido aceita as guias por UF"`
}

func (s *Service) Resumo(ctx context.Context, competencia string) (ContadorResumoEmpresa, error) {
	p, err := contadorEmpresa(ctx, "")
	if err != nil {
		return ContadorResumoEmpresa{}, err
	}
	mes, err := s.mesDe(competencia)
	if err != nil {
		return ContadorResumoEmpresa{}, err
	}
	out := ContadorResumoEmpresa{Competencia: mes.Format("2006-01"), Lojas: []ContadorLojaResumo{}, FechadoAte: map[string]string{}, Escopos: []string{}, Geracoes: []ContabGeracao{}}
	for _, e := range Escopos {
		if p.Can(e.Chave) {
			out.Escopos = append(out.Escopos, e.Chave)
		}
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := atualizarResumo(ctx, tx, mes); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT nome FROM tenants WHERE id = app_tenant()`).Scan(&out.Empresa); err != nil {
			return err
		}
		permitidas, todas, err := perms.Lojas(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT l.id, l.nome, coalesce(l.cnpj,''), coalesce(f.ie,''), coalesce(f.uf,''), coalesce(f.crt, 0), coalesce(f.efd_obrigatoria, false), coalesce(f.efd_difal_st, false)
			FROM lojas l LEFT JOIN fiscal_lojas f ON f.loja_id = l.id WHERE l.ativo AND ($2::boolean OR l.id = ANY($1::uuid[])) ORDER BY l.nome`, nuloLojas(permitidas), todas)
		if err != nil {
			return err
		}
		out.Lojas, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ContadorLojaResumo, error) {
			var l ContadorLojaResumo
			var crt int16
			var obrig bool
			err := r.Scan(&l.ID, &l.Nome, &l.CNPJ, &l.IE, &l.UF, &crt, &obrig, &l.EFDDifalST)
			l.Regime = regimeDe(crt)
			l.EFDDispensada = sped.DispensadaDeEFD(int(crt), obrig)
			return l, err
		})
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT notas_saida, notas_entrada, xml_status, sped_icms_status, periodo_fechado FROM contab_competencias WHERE competencia = $1::date`, mes.Format("2006-01-02")).
			Scan(&out.NotasSaida, &out.NotasEntrada, &out.XMLStatus, &out.SpedStatus, &out.Fechado); err != nil {
			return err
		}
		for _, a := range fechamento.Areas() {
			ate, err := fechamento.BloqueadoAte(ctx, tx, a)
			if err != nil {
				return err
			}
			out.FechadoAte[string(a)] = ate
		}
		out.Geracoes, err = listarGeracoes(ctx, tx, mes)
		return err
	})
	return out, err
}

// ---------- Fechamento de período (CT-07) ----------

type ContabFecharInput struct {
	Competencia string `json:"competencia" pattern:"^\\d{4}-\\d{2}$" doc:"AAAA-MM; só mês já encerrado"`
	Confirmar   bool   `json:"confirmar,omitempty" required:"false" doc:"Fechar mesmo com avisos"`
}

type ContabAvisoPeriodo struct {
	Codigo string `json:"codigo"`
	Texto  string `json:"texto"`
}

type ContabFecharOut struct {
	Fechado bool                 `json:"fechado"`
	Avisos  []ContabAvisoPeriodo `json:"avisos" doc:"Se houver avisos e «confirmar» não vier, nada é fechado"`
}

// FecharPeriodo trava vendas, compras, financeiro e estoque até o último dia do mês (a mesma tabela do OE-01). Antes confere o
// que costuma ficar para trás; com avisos pede a confirmação.
func (s *Service) FecharPeriodo(ctx context.Context, in ContabFecharInput) (ContabFecharOut, error) {
	p, err := contadorEmpresa(ctx, EscPeriodo)
	if err != nil {
		return ContabFecharOut{}, err
	}
	mes, err := s.mesDe(in.Competencia)
	if err != nil {
		return ContabFecharOut{}, err
	}
	ultimo := br.FimMes(mes)
	if !ultimo.Before(time.Date(s.Now().In(br.Fuso).Year(), s.Now().In(br.Fuso).Month(), s.Now().In(br.Fuso).Day(), 0, 0, 0, 0, br.Fuso)) {
		return ContabFecharOut{}, apperr.Invalid(map[string]string{"competencia": "O mês ainda não terminou: só é possível fechar um mês encerrado."})
	}
	out := ContabFecharOut{Avisos: []ContabAvisoPeriodo{}}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if n, err := pendenciasQueBloqueiam(ctx, tx, mes); err != nil {
			return err
		} else if n > 0 {
			return apperr.Conflict(texto.Plural(n, "pendência aberta impede", "pendências abertas impedem") + " o fechamento: resolva na aba Pendências.")
		}
		var rascunho, incertas int
		ini, fim := mes.Format("2006-01-02"), mes.AddDate(0, 1, 0).Format("2006-01-02")
		if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status = 'rascunho'), count(*) FILTER (WHERE emissao_incerta OR status = 'rejeitada') FROM notas_fiscais
			WHERE deleted_at IS NULL AND ambiente = 1 AND emissao >= $1::date AND emissao < $2::date`, ini, fim).Scan(&rascunho, &incertas); err != nil {
			return err
		}
		if rascunho > 0 {
			out.Avisos = append(out.Avisos, ContabAvisoPeriodo{"notas_em_digitacao", texto.Plural(rascunho, "nota", "notas") + " ainda em digitação no mês."})
		}
		if incertas > 0 {
			out.Avisos = append(out.Avisos, ContabAvisoPeriodo{"notas_incertas", texto.Plural(incertas, "nota rejeitada", "notas rejeitadas") + " ou com situação incerta na SEFAZ."})
		}
		if n, _, achou, err := bloqueantesVivos(ctx, tx, "sped_icms_ipi", mes); err != nil {
			return err
		} else if !achou {
			out.Avisos = append(out.Avisos, ContabAvisoPeriodo{"sped_nao_gerado", "O SPED EFD ICMS/IPI do mês ainda não foi gerado."})
		} else if n > 0 {
			out.Avisos = append(out.Avisos, ContabAvisoPeriodo{"sped_com_pendencias", "O último SPED gerado tem " + texto.Plural(n, "pendência que bloqueia", "pendências que bloqueiam") + "."})
		}
		if len(out.Avisos) > 0 && !in.Confirmar {
			return nil
		}
		dia := ultimo.Format("2006-01-02")
		antes := map[string]any{}
		for _, a := range fechamento.Areas() {
			atual, err := fechamento.BloqueadoAte(ctx, tx, a)
			if err != nil {
				return err
			}
			antes[string(a)] = atual
			if atual >= dia {
				continue // já fechado além deste mês: não reabre nada
			}
			if _, err := fechamento.DefinirNaTx(ctx, tx, a, dia); err != nil {
				return err
			}
		}
		out.Fechado = true
		if err := audit.Log(ctx, tx, "contab_periodo", uuid.Must(uuid.NewV7()), "periodo_fechado", map[string]any{"competencia": mes.Format("2006-01"), "ate": dia, "antes": antes, "avisos": len(out.Avisos)}); err != nil {
			return err
		}
		return atualizarResumo(ctx, tx, mes)
	})
	_ = p
	return out, err
}

type ContabReabrirInput struct {
	Competencia string `json:"competencia" pattern:"^\\d{4}-\\d{2}$"`
	Motivo      string `json:"motivo" minLength:"3" maxLength:"300" doc:"Obrigatório: o outro lado é avisado com o motivo"`
}

// ReabrirPeriodo (contador): ver reabrir.
func (s *Service) ReabrirPeriodo(ctx context.Context, in ContabReabrirInput) (ContabFecharOut, error) {
	if _, err := contadorEmpresa(ctx, EscPeriodo); err != nil {
		return ContabFecharOut{}, err
	}
	return s.reabrir(ctx, in, "contador")
}

// ReabrirPeriodoEmpresa (empresa): quem tem a permissão de fechamento, pessoa logada, reabre com motivo e o contador é avisado.
func (s *Service) ReabrirPeriodoEmpresa(ctx context.Context, in ContabReabrirInput) (ContabFecharOut, error) {
	if err := perms.RequireHumano(ctx, fechamento.PermDefinir, "Somente um usuário conectado pode reabrir o período."); err != nil {
		return ContabFecharOut{}, err
	}
	return s.reabrir(ctx, in, "empresa")
}

// reabrir reabre só o mês MAIS RECENTE que está fechado (a data de fechamento é uma só: reabrir um mês do meio reabriria os
// seguintes). Volta a data para o dia anterior ao mês, com motivo, auditoria e aviso por e-mail ao outro lado.
func (s *Service) reabrir(ctx context.Context, in ContabReabrirInput, lado string) (ContabFecharOut, error) {
	motivo := strings.TrimSpace(in.Motivo)
	if len([]rune(motivo)) < 3 {
		return ContabFecharOut{}, apperr.Invalid(map[string]string{"motivo": "Informe o motivo da reabertura."})
	}
	mes, err := s.mesDe(in.Competencia)
	if err != nil {
		return ContabFecharOut{}, err
	}
	ini, ultimo := mes.Format("2006-01-02"), br.FimMes(mes).Format("2006-01-02")
	anterior := mes.AddDate(0, 0, -1).Format("2006-01-02")
	p := authctx.Atual(ctx)
	var empresa, emailContador, nomeContador string
	var destinos []string
	out := ContabFecharOut{Avisos: []ContabAvisoPeriodo{}}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		mexeu := false
		for _, a := range fechamento.Areas() {
			ate, err := fechamento.BloqueadoAte(ctx, tx, a)
			if err != nil {
				return err
			}
			if ate == "" || ate < ini {
				continue
			}
			if ate > ultimo {
				return apperr.Conflict("Há um mês posterior fechado. Reabra primeiro o mês mais recente.")
			}
			if _, err := fechamento.DefinirNaTx(ctx, tx, a, anterior); err != nil {
				return err
			}
			mexeu = true
		}
		if !mexeu {
			return apperr.Conflict("Este mês não está fechado.")
		}
		if err := audit.Log(ctx, tx, "contab_periodo", uuid.Must(uuid.NewV7()), "periodo_reaberto", map[string]any{"competencia": mes.Format("2006-01"), "motivo": motivo, "por": lado}); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT nome FROM tenants WHERE id = app_tenant()`).Scan(&empresa); err != nil {
			return err
		}
		// Sem vínculo conectado e-mail e nome ficam vazios, como antes; erro de banco volta (ROB-51).
		if _, err := db.Opcional(tx.QueryRow(ctx, `SELECT v.email_convidado, v.nome FROM contab_vinculos v WHERE v.status = 'conectado'`), &emailContador, &nomeContador); err != nil {
			return err
		}
		if lado == "contador" {
			rows, err := tx.Query(ctx, `SELECT u.email FROM users u JOIN grupos_acesso g ON g.id = u.grupo_id WHERE u.ativo AND g.permissoes && ARRAY['*','config.fechamento','config.contabilidade']`)
			if err != nil {
				return err
			}
			destinos, err = pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil {
				return err
			}
		}
		out.Fechado = false
		return atualizarResumo(ctx, tx, mes)
	})
	if err != nil {
		return out, err
	}
	corpo := fmt.Sprintf("O período de %s de %s foi reaberto por %s (%s).\n\nMotivo: %s\n", mes.Format("01/2006"), empresa, p.Nome, lado, motivo)
	if lado == "empresa" && emailContador != "" {
		destinos = []string{emailContador}
	}
	for _, d := range destinos {
		if err := s.mail.Enviar(ctx, pmail.Msg{Para: d, Assunto: "Período " + mes.Format("01/2006") + " reaberto - " + empresa, Corpo: corpo}); err != nil {
			slog.ErrorContext(ctx, "contabilidade: aviso de reabertura", "err", err)
		}
	}
	return out, nil
}

var _ = json.Marshal
