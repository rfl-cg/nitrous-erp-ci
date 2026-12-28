package notas

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// ---------- Naturezas de operação ----------

type NaturezaPadraoLoja struct {
	LojaID uuid.UUID `json:"loja_id" doc:"Loja a que o padrão vale"`
	Padrao string    `json:"padrao" enum:"venda,venda_contribuinte,cupom_fiscal,compra,transferencia" doc:"Tipo de nota em que a natureza é a sugerida nesta loja. Valores: venda, venda_contribuinte, cupom_fiscal, compra, transferencia."`
}

type NaturezaOperacaoInput struct {
	edicao.Precondicao
	Nome              string               `json:"nome" minLength:"1" maxLength:"120" doc:"Nome da natureza de operação"`
	Padrao            string               `json:"padrao,omitempty" required:"false" enum:"venda,venda_contribuinte,cupom_fiscal,compra,transferencia,devolucao,devolucao_compra," doc:"Marca a natureza sugerida em cada tipo de nota; apenas uma por tipo na empresa. Valores: venda, venda_contribuinte, cupom_fiscal, compra, transferencia, devolucao, devolucao_compra."`
	Tipo              string               `json:"tipo" enum:"entrada,saida" doc:"Entrada ou saída. Valores: entrada, saida."`
	Finalidade        int                  `json:"finalidade" enum:"1,2,3,4" doc:"1 NF-e normal, 2 complementar, 3 de ajuste, 4 devolução"`
	ConsumidorFinal   bool                 `json:"consumidor_final" doc:"Operação com consumidor final"`
	Atendimento       int                  `json:"atendimento" minimum:"0" maximum:"9" doc:"Indicador de presença: 0 não se aplica, 1 presencial, 2 internet, 3 telemarketing, 4 entrega em domicílio, 5 presencial fora do estabelecimento, 9 outros"`
	GrupoID           uuid.UUID            `json:"grupo_id" doc:"Grupo de tributação aplicado às notas com esta natureza"`
	CFOPInterno       string               `json:"cfop_interno" minLength:"4" maxLength:"4" doc:"CFOP das operações dentro do estado (4 dígitos)"`
	CFOPInterestadual string               `json:"cfop_interestadual" minLength:"4" maxLength:"4" doc:"CFOP das operações para outro estado (4 dígitos)"`
	InfoComplementar  string               `json:"info_complementar,omitempty" required:"false" maxLength:"2000" doc:"Texto incluído nas informações complementares da nota"`
	PadroesPorLoja    []NaturezaPadraoLoja `json:"padroes_por_loja,omitempty" maxItems:"200" required:"false" doc:"Padrões específicos das lojas. Omitir preserva os padrões das lojas que continuam disponíveis."`
	Lojas             []uuid.UUID          `json:"lojas" maxItems:"200" minItems:"1" doc:"Lojas em que a natureza fica disponível"`
}

type NaturezaOperacao struct {
	AtualizadoEm       time.Time `json:"atualizado_em"`
	SomenteHomologacao bool      `json:"somente_homologacao"`
	NaturezaOperacaoInput
	ID               uuid.UUID `json:"id"`
	GrupoNome        string    `json:"grupo_nome"`
	EmNotas          int       `json:"em_notas" doc:"Notas que usam a natureza"`
	EmRegras         int       `json:"em_regras" doc:"Regras fiscais (de produtos, grupos de produtos e por NCM) que citam a natureza pelo nome; acompanham o nome novo quando ela é renomeada"`
	EmItens          int       `json:"em_itens" doc:"Produtos com regra fiscal que cita a natureza"`
	EmGruposProdutos int       `json:"em_grupos_produtos" doc:"Grupos de produtos com regra fiscal que cita a natureza"`
	EmRegrasNCM      int       `json:"em_regras_ncm" doc:"Regras por NCM que citam a natureza"`
	NomeRepetido     bool      `json:"nome_repetido" doc:"Há outra natureza com o mesmo nome (sem contar maiúsculas): as regras fiscais continuam valendo por ela"`
	CriadoEm         time.Time `json:"criado_em"`
}

const naturezaCols = `n.id, n.somente_homologacao, n.nome, n.padrao, n.tipo, n.finalidade::int, n.consumidor_final, n.atendimento::int, n.grupo_id, n.cfop_interno, n.cfop_interestadual,
	n.info_complementar, n.lojas,
 coalesce((SELECT jsonb_agg(jsonb_build_object('loja_id', p.loja_id, 'padrao', p.padrao) ORDER BY p.loja_id)
 FROM fiscal_naturezas_padroes_loja p WHERE p.tenant_id = n.tenant_id AND p.natureza_id = n.id), '[]'::jsonb),
 g.nome, (SELECT count(*) FROM notas_fiscais f WHERE f.natureza_id = n.id AND f.deleted_at IS NULL)::int, n.created_at, n.updated_at`

func lerNatureza(r pgx.Row) (NaturezaOperacao, error) {
	var n NaturezaOperacao
	err := r.Scan(&n.ID, &n.SomenteHomologacao, &n.Nome, &n.Padrao, &n.Tipo, &n.Finalidade, &n.ConsumidorFinal, &n.Atendimento, &n.GrupoID, &n.CFOPInterno, &n.CFOPInterestadual,
		&n.InfoComplementar, &n.Lojas, &n.PadroesPorLoja, &n.GrupoNome, &n.EmNotas, &n.CriadoEm, &n.AtualizadoEm)
	if n.Lojas == nil {
		n.Lojas = []uuid.UUID{}
	}
	return n, err
}

type FiltroNaturezas struct {
	httpapi.ListParams
	LojaID string `query:"loja_id" doc:"Só as naturezas disponíveis nesta loja"`
	Tipo   string `query:"tipo" enum:"entrada,saida," doc:"Somente entrada ou somente saída"`
}

func (s *Service) ListarNaturezas(ctx context.Context, fl FiltroNaturezas) (httpapi.Page[NaturezaOperacao], error) {
	out := httpapi.Page[NaturezaOperacao]{Items: []NaturezaOperacao{}}
	if err := podeVerAux(ctx); err != nil {
		return out, err
	}
	j := s.paginar(ctx, fl.ListParams)
	out.Page, out.PerPage = j.Page, j.Per
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		termos := busca.Termos(fl.Q)
		fuzzy, err := busca.Sonda(ctx, tx, "fiscal_naturezas", busca.SemAcento("nome"), termos)
		if err != nil {
			return err
		}
		c := db.NovasCondicoes("NOT n.somente_homologacao")
		if cond, a := busca.Todas(busca.SemAcento("n.nome"), termos, fuzzy, false, c.Args); cond != "" {
			c.Raw(cond)
			c.Args = a
		}
		f := apperr.Fields{}
		loja, temLoja := db.IDFiltro(f, "loja_id", fl.LojaID, db.TodasAsLojas)
		if err := f.Err(); err != nil {
			return err
		}
		if temLoja {
			if err := perms.RequireLoja(ctx, tx, loja); err != nil {
				return err
			}
			c.Add("? = ANY(n.lojas)", loja)
		}
		if fl.Tipo != "" {
			c.Add("n.tipo = ?", fl.Tipo)
		}
		w := strings.Join(c.Onde, " AND ")
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM fiscal_naturezas n WHERE `+w, c.Args...).Scan(&out.Total); err != nil {
			return err
		}
		ord := "n.nome " + db.DirecaoDe(fl.Order)
		limite, argsJ := j.SQLParam(c.Proximo())
		c.Args = append(c.Args, argsJ...)
		// x:ok sql: ord é «n.nome» mais ASC/DESC (db.DirecaoDe); w com $n; limite/janela por inteiros (db.Janela/SQLJanela), nunca texto
		rows, err := tx.Query(ctx, fmt.Sprintf(`SELECT `+naturezaCols+` FROM fiscal_naturezas n JOIN fiscal_grupos g ON g.id = n.grupo_id WHERE %s ORDER BY %s%s`,
			w, ord, limite), c.Args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			n, err := lerNatureza(rows)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, n)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()
		return preencherUsoNasRegras(ctx, tx, out.Items)
	})
	return out, err
}

func obterNatureza(ctx context.Context, tx pgx.Tx, id uuid.UUID) (NaturezaOperacao, error) {
	n, err := lerNatureza(tx.QueryRow(ctx, `SELECT `+naturezaCols+` FROM fiscal_naturezas n JOIN fiscal_grupos g ON g.id = n.grupo_id WHERE n.id = $1`, id))
	if err == pgx.ErrNoRows {
		return n, apperr.NotFound("Natureza de operação")
	}
	return n, err
}

// obterNaturezaComUso é a natureza como a API a mostra, com as regras fiscais que a citam. A montagem da nota usa obterNatureza,
// que não conta nada.
func obterNaturezaComUso(ctx context.Context, tx pgx.Tx, id uuid.UUID) (NaturezaOperacao, error) {
	n, err := obterNatureza(ctx, tx, id)
	if err != nil {
		return n, err
	}
	uma := []NaturezaOperacao{n}
	err = preencherUsoNasRegras(ctx, tx, uma)
	return uma[0], err
}

func (s *Service) ObterNatureza(ctx context.Context, id uuid.UUID) (NaturezaOperacao, error) {
	if err := podeVerAux(ctx); err != nil {
		return NaturezaOperacao{}, err
	}
	var n NaturezaOperacao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		n, err = obterNaturezaComUso(ctx, tx, id)
		return err
	})
	return n, err
}

var reCFOP = regexp.MustCompile(`^[1-7]\d{3}$`)

func validarCFOP(f apperr.Fields, campo, cfop, quando, primeiros string) {
	if !reCFOP.MatchString(cfop) {
		f.Add(campo, "O CFOP tem 4 números.")
		return
	}
	if !strings.Contains(primeiros, cfop[:1]) {
		f.Add(campo, "CFOP incompatível: para "+quando+" o CFOP deve começar com "+strings.Join(strings.Split(primeiros, ""), " ou ")+".")
	}
}

func (s *Service) SalvarNatureza(ctx context.Context, id uuid.UUID, in NaturezaOperacaoInput) (NaturezaOperacao, error) {
	acao := "fiscal.auxiliares.criar"
	if id != uuid.Nil {
		acao = "fiscal.auxiliares.editar"
	}
	if err := perms.Require(ctx, acao); err != nil {
		return NaturezaOperacao{}, err
	}
	if f := (apperr.Fields{}); !texto.CabeLista(f, "lojas", len(in.Lojas), texto.MaxLojas, "A lista de lojas") || !texto.CabeLista(f, "padroes_por_loja", len(in.PadroesPorLoja), texto.MaxLojas, "A lista de padrões por loja") {
		return NaturezaOperacao{}, f.Err()
	}
	in.Nome = strings.TrimSpace(in.Nome)
	in.CFOPInterno, in.CFOPInterestadual = strings.TrimSpace(in.CFOPInterno), strings.TrimSpace(in.CFOPInterestadual)
	f := apperr.Fields{}
	if in.Nome == "" {
		f.Add("nome", "Informe o nome da natureza.")
	}
	if (in.Padrao == "devolucao" && (in.Tipo != "entrada" || in.Finalidade != 4)) ||
		(in.Padrao == "devolucao_compra" && (in.Tipo != "saida" || in.Finalidade != 4)) {
		f.Add("padrao", "O padrão de devolução exige finalidade 4 e direção compatível.")
	}
	if in.Tipo == "entrada" {
		validarCFOP(f, "cfop_interno", in.CFOPInterno, "entrada interna", "1")
		validarCFOP(f, "cfop_interestadual", in.CFOPInterestadual, "entrada interestadual", "23")
	} else {
		validarCFOP(f, "cfop_interno", in.CFOPInterno, "saída interna", "5")
		validarCFOP(f, "cfop_interestadual", in.CFOPInterestadual, "saída interestadual", "67")
	}
	locais := make(map[uuid.UUID]string, len(in.PadroesPorLoja))
	for _, p := range in.PadroesPorLoja {
		if !slices.Contains(in.Lojas, p.LojaID) {
			f.Add("padroes_por_loja", "A natureza precisa estar disponível na loja em que é padrão.")
		}
		if _, existe := locais[p.LojaID]; existe {
			f.Add("padroes_por_loja", "Informe um único tipo de padrão por loja para esta natureza.")
		}
		switch p.Padrao {
		case "venda", "venda_contribuinte", "cupom_fiscal", "compra", "transferencia":
		default:
			f.Add("padroes_por_loja", "Informe um tipo de padrão válido.")
		}
		locais[p.LojaID] = p.Padrao
	}
	var out NaturezaOperacao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := confere(ctx, tx, f, "lojas", "lojas", in.Lojas...); err != nil {
			return err
		}
		if err := confere(ctx, tx, f, "grupo_id", "grupos", in.GrupoID); err != nil {
			return err
		}
		if err := f.Err(); err != nil {
			return err
		}
		g, err := obterGrupo(ctx, tx, in.GrupoID)
		if err != nil {
			return err
		}
		if g.SomenteHomologacao && ctx.Value(contextoHomologacao{}) != true {
			return apperr.InvalidMsg("Grupo reservado ao roteiro de homologação.")
		}
		if err := travarPadroesNatureza(ctx, tx); err != nil {
			return err
		}
		var antes NaturezaOperacao
		if id != uuid.Nil {
			if err := edicao.ConferirLinha(ctx, tx, in.Versao, "Natureza de operação", `SELECT updated_at FROM fiscal_naturezas WHERE id = $1 FOR UPDATE`, id); err != nil {
				return err
			}
			antes, err = obterNatureza(ctx, tx, id)
			if err != nil {
				return err
			}
			if antes.SomenteHomologacao {
				return apperr.Conflict("Cadastro reservado ao roteiro de homologação.")
			}
		}
		if in.Padrao != "" { // a marca "padrão" muda de natureza
			if _, err := tx.Exec(ctx, `UPDATE fiscal_naturezas SET padrao = '', updated_at = clock_timestamp() WHERE padrao = $1 AND id <> $2`, in.Padrao, id); err != nil {
				return err
			}
		}
		acaoLog := "atualizada"
		if id == uuid.Nil {
			id, acaoLog = uuid.Must(uuid.NewV7()), "criada"
			if _, err := tx.Exec(ctx, `INSERT INTO fiscal_naturezas (id, tenant_id, nome, grupo_id, cfop_interno, cfop_interestadual, created_by, somente_homologacao) VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7)`,
				id, in.Nome, in.GrupoID, in.CFOPInterno, in.CFOPInterestadual, authctx.Atual(ctx).AtorID(), ctx.Value(contextoHomologacao{}) == true); err != nil {
				return db.ConflitoEmCampo(err, "nome", "Já existe uma natureza com este nome.")
			}
		}
		dados := map[string]any{"nome": in.Nome}
		if acaoLog == "atualizada" && antes.Nome != in.Nome {
			// Antes de gravar o nome novo: a contagem das regras e a de nomes repetidos olham o nome atual.
			regras, err := renomearRegrasDaNatureza(ctx, tx, antes, in.Nome)
			if err != nil {
				return err
			}
			dados["nome_anterior"], dados["regras_fiscais_atualizadas"] = antes.Nome, regras
		}
		if _, err := tx.Exec(ctx, `UPDATE fiscal_naturezas SET nome=$2, padrao=$3, tipo=$4, finalidade=$5, consumidor_final=$6, atendimento=$7, grupo_id=$8,
				cfop_interno=$9, cfop_interestadual=$10, info_complementar=$11, lojas=$12, updated_at=clock_timestamp() WHERE id=$1`,
			id, in.Nome, in.Padrao, in.Tipo, in.Finalidade, in.ConsumidorFinal, in.Atendimento, in.GrupoID, in.CFOPInterno, in.CFOPInterestadual, strings.TrimSpace(in.InfoComplementar), in.Lojas); err != nil {
			return db.ConflitoEmCampo(err, "nome", "Já existe uma natureza com este nome.")
		}
		if err := salvarPadroesNatureza(ctx, tx, id, antes.PadroesPorLoja, in, locais); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "fiscal_natureza", id, acaoLog, dados); err != nil {
			return err
		}
		out, err = obterNaturezaComUso(ctx, tx, id)
		return err
	})
	return out, err
}

func (s *Service) ExcluirNatureza(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, "fiscal.auxiliares.excluir"); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := travarPadroesNatureza(ctx, tx); err != nil {
			return err
		}
		n, err := obterNaturezaComUso(ctx, tx, id)
		if err != nil {
			return err
		}
		if n.EmNotas > 0 {
			return apperr.Conflict("Esta natureza é usada por " + texto.Plural(n.EmNotas, "nota fiscal", "notas fiscais") + " e não pode ser excluída.")
		}
		if n.EmRegras > 0 && !n.NomeRepetido {
			return apperr.Conflict("Esta natureza é citada nas regras fiscais de " + ondeCitaNatureza(n) + ". Remova-a dessas regras antes de excluir.")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM fiscal_naturezas WHERE id = $1`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "fiscal_natureza", id, "excluida", map[string]any{"nome": n.Nome})
	})
}
