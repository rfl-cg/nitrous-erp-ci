package plataforma

import (
	"context"
	"errors"
	"log/slog"
	"nitrous/api/internal/platform/br"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/planos"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/texto"
)

// Situações aceitas (CD-02). Os planos vêm do catálogo da plataforma (plataforma_planos, EMP-04), não de uma lista fixa.
var Situacoes = []string{"teste", "ativa", "suspensa", "cancelada"}

// ---------- Tamanho por empresa (estimativa, em cache) ----------

type cacheTamanhos struct {
	em    time.Time
	bytes map[uuid.UUID]int64
}

const validadeTamanhos = 15 * time.Minute

func (s *Service) tamanhos(ctx context.Context) map[uuid.UUID]int64 {
	s.mu.Lock()
	if s.tamCache.bytes != nil && s.Now().Sub(s.tamCache.em) < validadeTamanhos {
		m := s.tamCache.bytes
		s.mu.Unlock()
		return m
	}
	s.mu.Unlock()
	m := map[uuid.UUID]int64{}
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT empresa_id, bytes FROM app_console_tamanho_empresas()`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			var b int64
			if err := rows.Scan(&id, &b); err != nil {
				return err
			}
			m[id] = b
		}
		return rows.Err()
	})
	if err != nil {
		slog.ErrorContext(ctx, "console: tamanho por empresa", "err", err)
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.tamCache.bytes
	}
	s.mu.Lock()
	s.tamCache = cacheTamanhos{em: s.Now(), bytes: m}
	s.mu.Unlock()
	return m
}

// ---------- Lista ----------

type FiltroEmpresas struct {
	Q        string
	Situacao string
	Plano    string
	Ordem    string // criada_em, nome, ultimo_acesso
	Desc     bool
	Pagina   int
	PorPag   int
}

type EmpresaResumo struct {
	ID           uuid.UUID  `json:"id"`
	Nome         string     `json:"nome"`
	RazaoSocial  string     `json:"razao_social"`
	CNPJ         string     `json:"cnpj"`
	Cidade       string     `json:"cidade"`
	UF           string     `json:"uf"`
	Plano        string     `json:"plano"`
	Situacao     string     `json:"situacao"`
	TesteAte     *time.Time `json:"teste_ate,omitempty"`
	CriadaEm     time.Time  `json:"criada_em"`
	UltimoAcesso *time.Time `json:"ultimo_acesso,omitempty"`
	Usuarios     int        `json:"usuarios"`
	Lojas        int        `json:"lojas"`
	PedidosMes   int        `json:"pedidos_mes"`
	NotasMes     int        `json:"notas_mes"`
	EspacoBytes  int64      `json:"espaco_bytes" doc:"Estimativa: tamanho das tabelas repartido pela fração de linhas da empresa"`
}

type ResumoEmpresas struct {
	Ativas           int `json:"ativas"`
	EmTeste          int `json:"em_teste"`
	TesteTerminaEm7  int `json:"teste_termina_em_7_dias"`
	Suspensas        int `json:"suspensas"`
	Canceladas30Dias int `json:"canceladas_30_dias"`
	Total            int `json:"total"`
}

type EmpresasPagina struct {
	Itens  []EmpresaResumo `json:"itens"`
	Total  int             `json:"total" doc:"Empresas que passam pelos filtros"`
	Pagina int             `json:"pagina"`
	PorPag int             `json:"por_pagina"`
	Resumo ResumoEmpresas  `json:"resumo"`
}

func (s *Service) Empresas(ctx context.Context, f FiltroEmpresas) (EmpresasPagina, error) {
	if _, err := s.Dono(ctx); err != nil {
		return EmpresasPagina{}, err
	}
	if f.Situacao != "" && !slices.Contains(Situacoes, f.Situacao) {
		return EmpresasPagina{}, apperr.Invalid(map[string]string{"situacao": "Situação desconhecida."})
	}
	// SysTx: fora do tenant, sem consultar o padrão da empresa (NovaJanela com o padrão fixo de sempre).
	jan := db.NovaJanela(f.Pagina, f.PorPag, 25, 200)
	f.Pagina, f.PorPag = jan.Page, jan.Per
	ordem := map[string]string{"criada_em": "t.created_at", "nome": "lower(t.nome)", "ultimo_acesso": "(SELECT max(u.ultimo_login) FROM users u WHERE u.tenant_id = t.id)"}[f.Ordem]
	if ordem == "" {
		ordem = "t.created_at"
	}
	dir := db.Direcao(f.Desc)
	q := strings.TrimSpace(f.Q)
	like := db.Contem(q)
	cnpj := br.PedacoDeDoc(q)
	likeCNPJ := db.Contem(cnpj)
	out := EmpresasPagina{Itens: []EmpresaResumo{}, Pagina: f.Pagina, PorPag: f.PorPag}
	tam := s.tamanhos(ctx)
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		filtro := `
			FROM app_console_tenants() t
			LEFT JOIN LATERAL (SELECT id, razao_social, cnpj FROM app_console_lojas() WHERE tenant_id = t.id ORDER BY created_at, id LIMIT 1) l ON true
			LEFT JOIN app_console_fiscal_lojas() fl ON fl.tenant_id = t.id AND fl.loja_id = l.id
			WHERE ($1 = '' OR t.nome ILIKE $2 OR coalesce(l.razao_social, '') ILIKE $2 OR coalesce(fl.cidade, '') ILIKE $2
			       OR ($3 <> '' AND ` + db.DocumentoSQL("l.cnpj") + ` LIKE $4))
			  AND ($5 = '' OR t.situacao = $5) AND ($6 = '' OR t.plano = $6)`
		if err := tx.QueryRow(ctx, `SELECT count(*)::int `+filtro, q, like, cnpj, likeCNPJ, f.Situacao, f.Plano).Scan(&out.Total); err != nil {
			return err
		}
		limite, argsJ := jan.SQLParam(7)
		rows, err := tx.Query(ctx, `
			SELECT t.id, t.nome, coalesce(l.razao_social, ''), coalesce(l.cnpj, ''), coalesce(fl.cidade, ''), coalesce(fl.uf, ''),
			       t.plano, t.situacao, t.teste_ate, t.created_at,
			       (SELECT max(u.ultimo_login) FROM users u WHERE u.tenant_id = t.id),
			       (SELECT count(*)::int FROM users u WHERE u.tenant_id = t.id AND u.ativo),
			       (SELECT count(*)::int FROM app_console_lojas() lj WHERE lj.tenant_id = t.id AND lj.ativo),
			       (SELECT count(*)::int FROM app_console_pedidos() p WHERE p.tenant_id = t.id AND p.deleted_at IS NULL AND p.etapa = 'venda'
			          AND p.created_at >= date_trunc('month', now() AT TIME ZONE 'America/Sao_Paulo') AT TIME ZONE 'America/Sao_Paulo'),
			       (SELECT count(*)::int FROM app_console_notas_fiscais() n WHERE n.tenant_id = t.id AND n.deleted_at IS NULL AND n.status = 'autorizada'
			          AND n.created_at >= date_trunc('month', now() AT TIME ZONE 'America/Sao_Paulo') AT TIME ZONE 'America/Sao_Paulo')
			       + (SELECT count(*)::int FROM app_console_notas_servico() n WHERE n.tenant_id = t.id AND n.deleted_at IS NULL AND n.status = 'aprovada'
			          AND n.created_at >= date_trunc('month', now() AT TIME ZONE 'America/Sao_Paulo') AT TIME ZONE 'America/Sao_Paulo')
			`+filtro+` ORDER BY `+ordem+` `+dir+`, t.id`+limite,
			append([]any{q, like, cnpj, likeCNPJ, f.Situacao, f.Plano}, argsJ...)...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var e EmpresaResumo
			if err := rows.Scan(&e.ID, &e.Nome, &e.RazaoSocial, &e.CNPJ, &e.Cidade, &e.UF, &e.Plano, &e.Situacao, &e.TesteAte, &e.CriadaEm,
				&e.UltimoAcesso, &e.Usuarios, &e.Lojas, &e.PedidosMes, &e.NotasMes); err != nil {
				return err
			}
			e.EspacoBytes = tam[e.ID]
			out.Itens = append(out.Itens, e)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT
			count(*) FILTER (WHERE situacao = 'ativa')::int,
			count(*) FILTER (WHERE situacao = 'teste')::int,
			count(*) FILTER (WHERE situacao = 'teste' AND teste_ate <= now() + interval '7 days')::int,
			count(*) FILTER (WHERE situacao = 'suspensa')::int,
			count(*) FILTER (WHERE situacao = 'cancelada' AND situacao_em >= now() - interval '30 days')::int,
			count(*)::int FROM app_console_tenants()`).Scan(&out.Resumo.Ativas, &out.Resumo.EmTeste, &out.Resumo.TesteTerminaEm7, &out.Resumo.Suspensas, &out.Resumo.Canceladas30Dias, &out.Resumo.Total)
	})
	return out, err
}

// ---------- Detalhe ----------

type LojaResumo struct {
	ID          uuid.UUID `json:"id"`
	Nome        string    `json:"nome"`
	RazaoSocial string    `json:"razao_social"`
	CNPJ        string    `json:"cnpj"`
	Ativa       bool      `json:"ativa"`
}

type EventoLinha struct {
	Quando *time.Time `json:"quando,omitempty" doc:"Vazio: ainda não ocorreu"`
	Tipo   string     `json:"tipo" enum:"cadastro,primeiro_acesso,primeira_venda,primeira_nota,ultima_atividade,console"`
	Texto  string     `json:"texto"`
}

type EmpresaDetalhe struct {
	EmpresaResumo
	SituacaoEm time.Time     `json:"situacao_em"`
	AdminNome  string        `json:"admin_nome"`
	AdminEmail string        `json:"admin_email"`
	ListaLojas []LojaResumo  `json:"lojas_lista"`
	Linha      []EventoLinha `json:"linha_do_tempo"`
	NotasNoMes int           `json:"notas_no_mes"`
	Acoes      []string      `json:"acoes_possiveis" doc:"estender_teste, mudar_plano, ativar, suspender, reativar, reenviar_convite"`
}

func (s *Service) Empresa(ctx context.Context, id uuid.UUID) (EmpresaDetalhe, error) {
	quem, err := s.Dono(ctx)
	if err != nil {
		return EmpresaDetalhe{}, err
	}
	var d EmpresaDetalhe
	d.ListaLojas, d.Linha = []LojaResumo{}, []EventoLinha{}
	tam := s.tamanhos(ctx)
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			SELECT t.id, t.nome, coalesce(l.razao_social, ''), coalesce(l.cnpj, ''), coalesce(fl.cidade, ''), coalesce(fl.uf, ''),
			       t.plano, t.situacao, t.teste_ate, t.created_at, t.situacao_em,
			       (SELECT max(u.ultimo_login) FROM users u WHERE u.tenant_id = t.id),
			       (SELECT count(*)::int FROM users u WHERE u.tenant_id = t.id AND u.ativo),
			       (SELECT count(*)::int FROM app_console_lojas() lj WHERE lj.tenant_id = t.id AND lj.ativo),
			       (SELECT count(*)::int FROM app_console_pedidos() p WHERE p.tenant_id = t.id AND p.deleted_at IS NULL AND p.etapa = 'venda'
			          AND p.created_at >= date_trunc('month', now() AT TIME ZONE 'America/Sao_Paulo') AT TIME ZONE 'America/Sao_Paulo'),
			       (SELECT count(*)::int FROM app_console_notas_fiscais() n WHERE n.tenant_id = t.id AND n.deleted_at IS NULL AND n.status = 'autorizada'
			          AND n.created_at >= date_trunc('month', now() AT TIME ZONE 'America/Sao_Paulo') AT TIME ZONE 'America/Sao_Paulo')
			       + (SELECT count(*)::int FROM app_console_notas_servico() n WHERE n.tenant_id = t.id AND n.deleted_at IS NULL AND n.status = 'aprovada'
			          AND n.created_at >= date_trunc('month', now() AT TIME ZONE 'America/Sao_Paulo') AT TIME ZONE 'America/Sao_Paulo')
			FROM app_console_tenants() t
			LEFT JOIN LATERAL (SELECT id, razao_social, cnpj FROM app_console_lojas() WHERE tenant_id = t.id ORDER BY created_at, id LIMIT 1) l ON true
			LEFT JOIN app_console_fiscal_lojas() fl ON fl.tenant_id = t.id AND fl.loja_id = l.id
			WHERE t.id = $1`, id).Scan(&d.ID, &d.Nome, &d.RazaoSocial, &d.CNPJ, &d.Cidade, &d.UF, &d.Plano, &d.Situacao, &d.TesteAte, &d.CriadaEm, &d.SituacaoEm,
			&d.UltimoAcesso, &d.Usuarios, &d.Lojas, &d.PedidosMes, &d.NotasMes)
		if err != nil {
			return err
		}
		d.NotasNoMes = d.NotasMes
		d.EspacoBytes = tam[d.ID]
		// contato do administrador: o usuário ativo mais antigo (o que criou a empresa)
		e := tx.QueryRow(ctx, `SELECT nome, email FROM users WHERE tenant_id = $1 AND ativo ORDER BY created_at, id LIMIT 1`, id).Scan(&d.AdminNome, &d.AdminEmail)
		if e != nil && !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
		rows, err := tx.Query(ctx, `SELECT id, nome, coalesce(razao_social, ''), coalesce(cnpj, ''), ativo FROM app_console_lojas() WHERE tenant_id = $1 ORDER BY created_at, id`, id)
		if err != nil {
			return err
		}
		for rows.Next() {
			var l LojaResumo
			if err := rows.Scan(&l.ID, &l.Nome, &l.RazaoSocial, &l.CNPJ, &l.Ativa); err != nil {
				rows.Close()
				return err
			}
			d.ListaLojas = append(d.ListaLojas, l)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		var acesso, venda, nota *time.Time
		if err := tx.QueryRow(ctx, `SELECT
			(SELECT min(created_at) FROM refresh_tokens WHERE tenant_id = $1),
			(SELECT min(created_at) FROM app_console_pedidos() WHERE tenant_id = $1 AND etapa = 'venda' AND deleted_at IS NULL),
			(SELECT least(
			   (SELECT min(created_at) FROM app_console_notas_fiscais() WHERE tenant_id = $1 AND status = 'autorizada' AND NOT simulado),
			   (SELECT min(created_at) FROM app_console_notas_servico() WHERE tenant_id = $1 AND status = 'aprovada' AND NOT simulada)))`, id).Scan(&acesso, &venda, &nota); err != nil {
			return err
		}
		criada := d.CriadaEm
		d.Linha = append(d.Linha,
			EventoLinha{Quando: &criada, Tipo: "cadastro", Texto: "Cadastro da empresa"},
			EventoLinha{Quando: acesso, Tipo: "primeiro_acesso", Texto: "Primeiro acesso"},
			EventoLinha{Quando: venda, Tipo: "primeira_venda", Texto: "Primeira venda"},
			EventoLinha{Quando: nota, Tipo: "primeira_nota", Texto: "Primeira nota fiscal"},
			EventoLinha{Quando: d.UltimoAcesso, Tipo: "ultima_atividade", Texto: "Última atividade"})
		// o que o dono fez nesta empresa pelo console, com o motivo: como a tela de auditoria, é só dele (CD-44)
		if quem.Papel != PapelDono {
			return nil
		}
		hist, err := tx.Query(ctx, `SELECT ocorrido_em, acao, motivo FROM plataforma_auditoria WHERE empresa_id = $1 ORDER BY ocorrido_em DESC LIMIT 20`, id)
		if err != nil {
			return err
		}
		defer hist.Close()
		for hist.Next() {
			var q time.Time
			var acao, motivo string
			if err := hist.Scan(&q, &acao, &motivo); err != nil {
				return err
			}
			d.Linha = append(d.Linha, EventoLinha{Quando: &q, Tipo: "console", Texto: rotuloAcao(acao) + ": " + motivo})
		}
		return hist.Err()
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return EmpresaDetalhe{}, apperr.NotFound("Empresa")
	}
	if err != nil {
		return EmpresaDetalhe{}, err
	}
	d.Acoes = acoesPossiveis(d.Situacao)
	return d, nil
}

func rotuloAcao(a string) string {
	switch a {
	case "empresa.criar":
		return "Empresa criada"
	case "empresa.estender_teste":
		return "Teste estendido"
	case "empresa.mudar_plano":
		return "Plano alterado"
	case "empresa.ativar":
		return "Empresa ativada (plano contratado)"
	case "empresa.suspender":
		return "Empresa suspensa"
	case "empresa.reativar":
		return "Empresa reativada"
	case "empresa.reenviar_convite":
		return "Convite reenviado"
	}
	return a
}

func acoesPossiveis(situacao string) []string {
	a := []string{"mudar_plano", "reenviar_convite"}
	switch situacao {
	case "teste":
		a = append([]string{"estender_teste", "ativar"}, a...)
		a = append(a, "suspender")
	case "ativa":
		a = append(a, "suspender")
	case "suspensa":
		a = append(a, "reativar")
	}
	return a
}

// ---------- Ações ----------

type AcaoEmpresaEntrada struct {
	Acao   string `json:"acao" enum:"estender_teste,mudar_plano,ativar,suspender,reativar,reenviar_convite"`
	Motivo string `json:"motivo" minLength:"10" maxLength:"300" doc:"Obrigatório (mínimo 10 caracteres): é registrado na auditoria do console"`
	Dias   int    `json:"dias,omitempty" required:"false" minimum:"1" maximum:"90" doc:"estender_teste: quantos dias somar (padrão 7)"`
	Plano  string `json:"plano,omitempty" required:"false" doc:"mudar_plano: código de um plano ativo do catálogo (GET /plataforma/planos)"`
}

// AplicarAcao executa a ação do dono sobre a empresa e a registra na auditoria, na mesma transação.
func (s *Service) AplicarAcao(ctx context.Context, id uuid.UUID, in AcaoEmpresaEntrada) (EmpresaDetalhe, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return EmpresaDetalhe{}, err
	}
	if in.Motivo, err = motivoObrigatorio(in.Motivo); err != nil {
		return EmpresaDetalhe{}, err
	}
	if p := authctx.Atual(ctx); in.Acao == "suspender" && p.TenantID == id {
		return EmpresaDetalhe{}, apperr.Conflict("Esta é a empresa do próprio dono: suspendê-la removeria o seu acesso ao console.")
	}
	if in.Acao == "reenviar_convite" {
		return s.reenviarConvite(ctx, d, id, in)
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if in.Acao == "mudar_plano" { // antes de travar a empresa: não cruza com a exclusão de um plano
			if e := planos.TravarCatalogo(ctx, tx); e != nil {
				return e
			}
		}
		var nome, situacao, plano string
		var testeAte *time.Time
		if e := tx.QueryRow(ctx, `SELECT nome, situacao, plano, teste_ate FROM app_console_tenant_travar($1)`, id).Scan(&nome, &situacao, &plano, &testeAte); e != nil {
			if errors.Is(e, pgx.ErrNoRows) {
				return apperr.NotFound("Empresa")
			}
			return e
		}
		acao := Acao{AlvoTipo: "empresa", EmpresaID: id, AlvoNome: nome, Motivo: in.Motivo}
		agora := s.Now()
		switch in.Acao {
		case "estender_teste":
			if situacao != "teste" {
				return apperr.Conflict("Só é possível estender o teste de uma empresa em período de teste.")
			}
			dias := in.Dias
			if dias == 0 {
				dias = 7
			}
			base := agora
			if testeAte != nil && testeAte.After(base) {
				base = *testeAte
			}
			novo := base.AddDate(0, 0, dias)
			if _, e := tx.Exec(ctx, `SELECT app_console_tenant_atualizar($1, $2, $3, $4)`, id, situacao, plano, novo); e != nil {
				return e
			}
			acao.Nome, acao.Dados = "empresa.estender_teste", map[string]any{"dias": dias, "teste_ate_antes": testeAte, "teste_ate_depois": novo}
		case "mudar_plano":
			if ok, e := planoExiste(ctx, tx, in.Plano, true); e != nil {
				return e
			} else if !ok {
				return apperr.Invalid(map[string]string{"plano": "Escolha um plano do catálogo."})
			}
			if in.Plano == plano {
				return apperr.Conflict("A empresa já está neste plano.")
			}
			if _, e := tx.Exec(ctx, `SELECT app_console_tenant_atualizar($1, $2, $3, $4)`, id, situacao, in.Plano, testeAte); e != nil {
				return e
			}
			// as condições anteriores eram do plano antigo
			contratos, e := apagarContratos(ctx, tx, "", id)
			if e != nil {
				return e
			}
			acao.Nome, acao.Dados = "empresa.mudar_plano", map[string]any{"de": plano, "para": in.Plano, "contratos": contratos}
		case "ativar":
			// o cliente contratou o plano: sai do teste e os limites do plano passam a valer (EMP-04)
			if situacao != "teste" {
				return apperr.Conflict("Só é possível ativar uma empresa em período de teste.")
			}
			if _, e := tx.Exec(ctx, `SELECT app_console_tenant_atualizar($1, $2, $3, $4)`, id, "ativa", plano, testeAte); e != nil {
				return e
			}
			acao.Nome, acao.Dados = "empresa.ativar", map[string]any{"plano": plano, "teste_ate": testeAte}
		case "suspender":
			if situacao != "teste" && situacao != "ativa" {
				return apperr.Conflict("Só é possível suspender uma empresa ativa ou em teste.")
			}
			if _, e := tx.Exec(ctx, `SELECT app_console_tenant_atualizar($1, $2, $3, $4)`, id, "suspensa", plano, testeAte); e != nil {
				return e
			}
			acao.Nome, acao.Dados = "empresa.suspender", map[string]any{"de": situacao}
		case "reativar":
			if situacao != "suspensa" {
				return apperr.Conflict("Só é possível reativar uma empresa suspensa.")
			}
			para := "ativa"
			if testeAte != nil && testeAte.After(agora) {
				para = "teste"
			}
			if _, e := tx.Exec(ctx, `SELECT app_console_tenant_atualizar($1, $2, $3, $4)`, id, para, plano, testeAte); e != nil {
				return e
			}
			acao.Nome, acao.Dados = "empresa.reativar", map[string]any{"para": para}
		default:
			return apperr.Invalid(map[string]string{"acao": "Ação desconhecida."})
		}
		return s.auditarTx(ctx, tx, d, acao)
	})
	if err != nil {
		return EmpresaDetalhe{}, err
	}
	if in.Acao != "reenviar_convite" {
		s.invalidarBloqueadas() // suspensão, reativação e fim do teste (estender) valem já na próxima requisição da empresa
		s.planoMudou()
	}
	return s.Empresa(ctx, id)
}

func (s *Service) reenviarConvite(ctx context.Context, d Dono, id uuid.UUID, in AcaoEmpresaEntrada) (EmpresaDetalhe, error) {
	var nome, email string
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if e := tx.QueryRow(ctx, `SELECT nome FROM app_console_tenants() WHERE id = $1`, id).Scan(&nome); e != nil {
			if errors.Is(e, pgx.ErrNoRows) {
				return apperr.NotFound("Empresa")
			}
			return e
		}
		e := tx.QueryRow(ctx, `SELECT email FROM users WHERE tenant_id = $1 AND ativo ORDER BY created_at, id LIMIT 1`, id).Scan(&email)
		if errors.Is(e, pgx.ErrNoRows) {
			return apperr.Conflict("A empresa não tem administrador ativo para receber o convite.")
		}
		return e
	})
	if err != nil {
		return EmpresaDetalhe{}, err
	}
	if s.senh == nil {
		return EmpresaDetalhe{}, apperr.Conflict("O envio de e-mails está indisponível.")
	}
	envio := s.senh.EnviarLinkSenha(ctx, email)
	dados := map[string]any{"para": texto.MascararEmailASCII(email), "enviado": envio == nil}
	if e := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return s.auditarTx(ctx, tx, d, Acao{Nome: "empresa.reenviar_convite", AlvoTipo: "empresa", EmpresaID: id, AlvoNome: nome, Motivo: in.Motivo, Dados: dados})
	}); e != nil {
		return EmpresaDetalhe{}, e
	}
	if envio != nil {
		return EmpresaDetalhe{}, envio
	}
	return s.Empresa(ctx, id)
}
