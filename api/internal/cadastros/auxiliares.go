package cadastros

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// ---------- Tipos de contato e de endereço ----------

type TipoAux struct {
	ID           uuid.UUID `json:"id"`
	Nome         string    `json:"nome"`
	AtualizadoEm time.Time `json:"atualizado_em"`
}

type TipoAuxInput struct {
	edicao.Precondicao
	Nome string `json:"nome" minLength:"1" maxLength:"60"`
}

// Tabela auxiliar: "tipos_contato" ou "tipos_endereco".
type Aux string

const (
	TiposContato  Aux = "tipos_contato"
	TiposEndereco Aux = "tipos_endereco"
)

func (a Aux) nome() string {
	if a == TiposContato {
		return "Tipo de contato"
	}
	return "Tipo de endereço"
}

// entidade é o nome do registro no histórico (auditoria).
func (a Aux) entidade() string {
	if a == TiposContato {
		return "tipo_contato"
	}
	return "tipo_endereco"
}

func (s *Service) ListarAux(ctx context.Context, a Aux, q string) ([]TipoAux, error) {
	var out []TipoAux
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		col, termos := busca.SemAcento("nome"), busca.Termos(q)
		fuzzy, err := busca.Sonda(ctx, tx, string(a), col, termos)
		if err != nil {
			return err
		}
		cond, args := busca.Todas(col, termos, fuzzy, false, nil)
		if cond == "" {
			cond = "true"
		}
		rows, err := tx.Query(ctx, `SELECT id, nome, updated_at FROM `+string(a)+` WHERE `+cond+` ORDER BY nome`, args...)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[TipoAux])
		return err
	})
	if out == nil {
		out = []TipoAux{}
	}
	return out, err
}

func (s *Service) SalvarAux(ctx context.Context, a Aux, id uuid.UUID, in TipoAuxInput) (TipoAux, error) {
	acao := "criar"
	if id != uuid.Nil {
		acao = "editar"
	}
	if err := perms.Require(ctx, "cadastros.auxiliares."+acao); err != nil {
		return TipoAux{}, err
	}
	t := TipoAux{ID: id, Nome: strings.TrimSpace(in.Nome)}
	if t.Nome == "" {
		return t, apperr.Invalid(map[string]string{"nome": "Informe o nome."})
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if id == uuid.Nil {
			t.ID = uuid.Must(uuid.NewV7())
			if err := tx.QueryRow(ctx, `INSERT INTO `+string(a)+` (id, tenant_id, nome) VALUES ($1, app_tenant(), $2) RETURNING updated_at`, t.ID, t.Nome).Scan(&t.AtualizadoEm); err != nil {
				return err
			}
			return audit.Log(ctx, tx, a.entidade(), t.ID, "criado", map[string]any{"nome": t.Nome})
		}
		if err := edicao.ConferirLinha(ctx, tx, in.Versao, a.nome(), `SELECT updated_at FROM `+string(a)+` WHERE id = $1 FOR UPDATE`, id); err != nil {
			return err
		}
		retrato, err := audit.Retratar(ctx, tx, `SELECT nome FROM `+string(a)+` WHERE id = $1`, id)
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `UPDATE `+string(a)+` SET nome = $2 WHERE id = $1 RETURNING updated_at`, id, t.Nome).Scan(&t.AtualizadoEm)
		if err == pgx.ErrNoRows {
			return apperr.NotFound(a.nome())
		}
		if err == nil && retrato.Mudou(ctx, &err) {
			err = audit.Log(ctx, tx, a.entidade(), id, "atualizado", map[string]any{"nome": t.Nome})
		}
		return err
	})
	return t, db.ConflitoEmCampo(err, "nome", "Já existe um registro com este nome.", edicao.CodigoVersaoDesatualizada)
}

func (s *Service) ExcluirAux(ctx context.Context, a Aux, id uuid.UUID) error {
	if err := perms.Require(ctx, "cadastros.auxiliares.excluir"); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM `+string(a)+` WHERE id = $1`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.NotFound(a.nome())
		}
		return audit.Log(ctx, tx, a.entidade(), id, "excluido", nil)
	})
}

// ---------- Campos extras ----------

type CampoExtra struct {
	ID           uuid.UUID `json:"id"`
	Entidade     string    `json:"entidade" enum:"cliente,fornecedor,transportadora,funcionario,produto,servico,compra,cotacao,orcamento,venda,lancamento,oportunidade,prospeccao"`
	Nome         string    `json:"nome"`
	Tipo         string    `json:"tipo" enum:"texto,numero,data,lista,multipla,cpf,cnpj,sim_nao"`
	Opcoes       []string  `json:"opcoes"`
	Obrigatorio  bool      `json:"obrigatorio"`
	Ordem        int       `json:"ordem"`
	Impressao    string    `json:"impressao" enum:"preenchido,sempre,nunca" doc:"Quando o campo é impresso (compras e cotações)"`
	Filtravel    bool      `json:"filtravel" doc:"Pode ser usado como filtro nas listas (CRM e clientes); só estes campos entram no filtro indexado"`
	AtualizadoEm time.Time `json:"atualizado_em"`
}

type CampoExtraInput struct {
	edicao.Precondicao
	Entidade    string   `json:"entidade" enum:"cliente,fornecedor,transportadora,funcionario,produto,servico,compra,cotacao,orcamento,venda,lancamento,oportunidade,prospeccao"`
	Nome        string   `json:"nome" minLength:"1" maxLength:"60"`
	Tipo        string   `json:"tipo" enum:"texto,numero,data,lista,multipla,cpf,cnpj,sim_nao"`
	Opcoes      []string `json:"opcoes,omitempty" maxItems:"500" required:"false" doc:"Só para o tipo lista"`
	Obrigatorio bool     `json:"obrigatorio,omitempty" required:"false"`
	Ordem       int      `json:"ordem,omitempty" required:"false"`
	Impressao   string   `json:"impressao,omitempty" required:"false" enum:"preenchido,sempre,nunca,"`
	Filtravel   bool     `json:"filtravel,omitempty" required:"false" doc:"Habilita o filtro por este campo nas listas"`
}

type chaveCacheExtras struct{}

// extrasDe devolve as definições dos campos extras; dentro de um lote (ComCacheExtras) são lidas uma vez só.
func extrasDe(ctx context.Context, tx pgx.Tx, entidade string) ([]CampoExtra, error) {
	if c, ok := ctx.Value(chaveCacheExtras{}).(*cacheExtras); ok {
		if defs, ok := c.m[entidade]; ok {
			return defs, nil
		}
		defs, err := listarExtras(ctx, tx, entidade)
		if err == nil {
			c.m[entidade] = defs
		}
		return defs, err
	}
	return listarExtras(ctx, tx, entidade)
}

type cacheExtras struct{ m map[string][]CampoExtra }

// ComCacheExtras devolve o contexto em que a validação lê os campos extras uma vez só. Vale para uma transação (um bloco
// de migração): quem muda a definição dos campos não pode estar no meio.
func ComCacheExtras(ctx context.Context) context.Context {
	return context.WithValue(ctx, chaveCacheExtras{}, &cacheExtras{m: map[string][]CampoExtra{}})
}

func listarExtras(ctx context.Context, tx pgx.Tx, entidade string) ([]CampoExtra, error) {
	q := `SELECT id, entidade, nome, tipo, opcoes, obrigatorio, ordem, impressao, filtravel, updated_at FROM campos_extras`
	args := []any{}
	if entidade != "" {
		q += ` WHERE entidade = $1`
		args = append(args, entidade)
	}
	rows, err := tx.Query(ctx, q+` ORDER BY entidade, ordem, nome`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[CampoExtra])
}

func (s *Service) ListarCamposExtras(ctx context.Context, entidade string) ([]CampoExtra, error) {
	var out []CampoExtra
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = listarExtras(ctx, tx, entidade)
		return err
	})
	if out == nil {
		out = []CampoExtra{}
	}
	return out, err
}

func (s *Service) SalvarCampoExtra(ctx context.Context, id uuid.UUID, in CampoExtraInput) (CampoExtra, error) {
	acao := "criar"
	if id != uuid.Nil {
		acao = "editar"
	}
	if err := perms.Require(ctx, permExtras(in.Entidade, acao)); err != nil {
		return CampoExtra{}, err
	}
	if f := (apperr.Fields{}); !texto.CabeLista(f, "opcoes", len(in.Opcoes), texto.MaxOpcoes, "A lista de opções") {
		return CampoExtra{}, f.Err()
	}
	in.Nome = strings.TrimSpace(in.Nome)
	if in.Impressao == "" {
		in.Impressao = "preenchido"
	}
	if (in.Tipo == "lista" || in.Tipo == "multipla") && len(in.Opcoes) == 0 {
		return CampoExtra{}, apperr.Invalid(map[string]string{"opcoes": "Informe as opções da lista."})
	}
	if in.Opcoes == nil {
		in.Opcoes = []string{}
	}
	c := CampoExtra{ID: id, Entidade: in.Entidade, Nome: in.Nome, Tipo: in.Tipo, Opcoes: in.Opcoes, Obrigatorio: in.Obrigatorio, Ordem: in.Ordem, Impressao: in.Impressao, Filtravel: in.Filtravel}
	acaoSalvar := "atualizado"
	if id == uuid.Nil {
		acaoSalvar = "criado"
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		var retrato *audit.Estado
		if id != uuid.Nil {
			if retrato, err = audit.Retratar(ctx, tx, `SELECT * FROM campos_extras WHERE id = $1`, id); err != nil {
				return err
			}
		}
		defer func() {
			if err == nil && retrato.Mudou(ctx, &err) {
				err = audit.Log(ctx, tx, "campo_extra", c.ID, acaoSalvar, map[string]any{"entidade": c.Entidade, "tipo": c.Tipo})
			}
		}()
		if id == uuid.Nil {
			c.ID = uuid.Must(uuid.NewV7())
			return tx.QueryRow(ctx, `INSERT INTO campos_extras (id, tenant_id, entidade, nome, tipo, opcoes, obrigatorio, ordem, impressao, filtravel) VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9) RETURNING updated_at`,
				c.ID, c.Entidade, c.Nome, c.Tipo, c.Opcoes, c.Obrigatorio, c.Ordem, c.Impressao, c.Filtravel).Scan(&c.AtualizadoEm)
		}
		if err := edicao.ConferirLinha(ctx, tx, in.Versao, "Campo extra", `SELECT updated_at FROM campos_extras WHERE id = $1 FOR UPDATE`, id); err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `UPDATE campos_extras SET entidade=$2, nome=$3, tipo=$4, opcoes=$5, obrigatorio=$6, ordem=$7, impressao=$8, filtravel=$9 WHERE id=$1 RETURNING updated_at`,
			id, c.Entidade, c.Nome, c.Tipo, c.Opcoes, c.Obrigatorio, c.Ordem, c.Impressao, c.Filtravel).Scan(&c.AtualizadoEm)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Campo extra")
		}
		return err
	})
	return c, db.ConflitoEmCampo(err, "nome", "Já existe um campo com este nome.", edicao.CodigoVersaoDesatualizada)
}

// campos extras de produtos e serviços são opções auxiliares do módulo Itens
func permExtras(entidade, acao string) string {
	if entidade == "produto" || entidade == "servico" {
		return "itens.auxiliares." + acao
	}
	if entidade == "compra" || entidade == "cotacao" {
		return "estoque.auxiliares." + acao
	}
	if entidade == "lancamento" {
		return "financeiro.auxiliares." + acao
	}
	if entidade == "oportunidade" || entidade == "prospeccao" { // CRM de campo: quem edita as rotas configura os campos
		return "rotas.editar"
	}
	return "cadastros.auxiliares." + acao
}

// PermExcluirCampoExtra é a permissão do pedido do MCP para excluir um campo extra: ExcluirCampoExtra confere a do módulo da entidade
// do campo, que só o registro diz, então vale qualquer uma delas.
func PermExcluirCampoExtra() string {
	var l []string
	for _, entidade := range []string{"cliente", "produto", "compra", "lancamento"} { // um de cada módulo de permExtras
		l = append(l, permExtras(entidade, "excluir"))
	}
	return strings.Join(l, "|")
}

func (s *Service) ExcluirCampoExtra(ctx context.Context, id uuid.UUID) error {
	return s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		defer func() {
			if err == nil {
				err = audit.Log(ctx, tx, "campo_extra", id, "excluido", nil)
			}
		}()
		var entidade string
		if err := tx.QueryRow(ctx, `SELECT entidade FROM campos_extras WHERE id = $1`, id).Scan(&entidade); err != nil {
			return apperr.NotFound("Campo extra")
		}
		if err := perms.Require(ctx, permExtras(entidade, "excluir")); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `DELETE FROM campos_extras WHERE id = $1`, id)
		if err == nil && tag.RowsAffected() == 0 {
			return apperr.NotFound("Campo extra")
		}
		return err
	})
}

// validarExtras confere os valores informados contra a definição dos campos extras da entidade.
// Remove chaves desconhecidas e normaliza números e datas.
func validarExtras(ctx context.Context, tx pgx.Tx, entidade string, vals, gravados map[string]any, f apperr.Fields) error {
	return validarExtrasSe(ctx, tx, entidade, vals, gravados, f, nil)
}

// ExtrasGravados lê os campos extras que o registro já tem, para validarExtras não reler o que voltou igual (nil = registro novo
// ou não achado). `consulta` é um SELECT literal de campos_extras pelo id ($1) do chamador.
func ExtrasGravados(ctx context.Context, tx pgx.Tx, consulta string, id uuid.UUID) (map[string]any, error) {
	if id == uuid.Nil {
		return nil, nil
	}
	var gravados map[string]any
	err := tx.QueryRow(ctx, consulta, id).Scan(&gravados)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return gravados, err
}

// validarExtrasSe é validarExtras com «obrigatório» só para os campos em que exigir devolve true (nil = todos).
// O tipo e o formato do que veio são sempre conferidos.
func validarExtrasSe(ctx context.Context, tx pgx.Tx, entidade string, vals, gravados map[string]any, f apperr.Fields, exigir func(id string) bool) error {
	defs, err := extrasDe(ctx, tx, entidade)
	if err != nil {
		return err
	}
	conhecidos := map[string]bool{}
	for _, d := range defs {
		conhecidos[d.ID.String()] = true
		v, ok := vals[d.ID.String()]
		str := strings.TrimSpace(fmt.Sprint(v))
		if d.Tipo == "cnpj" {
			str = fmt.Sprint(v)
		}
		if !ok || v == nil || str == "" {
			if d.Obrigatorio && (exigir == nil || exigir(d.ID.String())) {
				f.Add("campos_extras."+d.ID.String(), "Preencha "+d.Nome+".")
			}
			delete(vals, d.ID.String())
			continue
		}
		switch d.Tipo {
		case "numero":
			// Texto é o que a pessoa digitou, em pt-BR, lido como nos filtros (numeroDigitado): «1.000» é mil, «1,5» e «1.5» são um e
			// meio. Número JSON (API, MCP, o valor que a tela devolve sem mexer) guarda o sentido: 1.234 segue 1,234.
			if s, texto := v.(string); texto {
				// campo que era de texto e virou número: o que já estava gravado e voltou igual não é relido (fica como está)
				if antigo, ok := gravados[d.ID.String()].(string); ok && antigo == s {
					break
				}
				v = num.SemMilhar(s)
			}
			n, ok := num.DeJSON(v)
			if !ok {
				f.Add("campos_extras."+d.ID.String(), d.Nome+" deve ser um número.")
			} else {
				vals[d.ID.String()] = num.JSONNumber(n)
			}
		case "data":
			if _, ok := br.DataISO(str); !ok {
				f.Add("campos_extras."+d.ID.String(), d.Nome+": use AAAA-MM-DD.")
			}
		case "lista":
			ok := false
			for _, o := range d.Opcoes {
				ok = ok || o == str
			}
			if !ok {
				f.Add("campos_extras."+d.ID.String(), d.Nome+": escolha uma das opções.")
			}
		case "multipla":
			escolhas := []string{}
			switch x := v.(type) {
			case []any:
				for _, e := range x {
					escolhas = append(escolhas, fmt.Sprint(e))
				}
			case []string:
				escolhas = x
			default:
				escolhas = strings.Split(str, ";")
			}
			validas := map[string]bool{}
			for _, o := range d.Opcoes {
				validas[o] = true
			}
			for _, e := range escolhas {
				if !validas[strings.TrimSpace(e)] {
					f.Add("campos_extras."+d.ID.String(), d.Nome+": escolha entre as opções.")
				}
			}
			vals[d.ID.String()] = escolhas
		case "sim_nao":
			b, ok := simNao(v)
			if !ok {
				f.Add("campos_extras."+d.ID.String(), d.Nome+": responda sim ou não.")
			} else {
				vals[d.ID.String()] = b
			}
		case "cpf":
			if !br.ValidCPF(str) {
				f.Add("campos_extras."+d.ID.String(), d.Nome+": CPF inválido.")
			}
			vals[d.ID.String()] = br.Digits(str)
		case "cnpj":
			if !br.ValidCNPJ(str) {
				f.Add("campos_extras."+d.ID.String(), d.Nome+": CNPJ inválido.")
			}
			vals[d.ID.String()] = br.DocCNPJ(str)
		default:
			vals[d.ID.String()] = str
		}
	}
	for k := range vals {
		if !conhecidos[k] {
			delete(vals, k)
		}
	}
	return nil
}

// ValidarExtrasSe expõe a validação a módulos em que «obrigatório» vale só em parte (CRM: na criação ou no campo tocado;
// oportunidades antigas continuam andando quando um campo passa a ser obrigatório).
func ValidarExtrasSe(ctx context.Context, tx pgx.Tx, entidade string, vals, gravados map[string]any, f apperr.Fields, exigir func(id string) bool) error {
	return validarExtrasSe(ctx, tx, entidade, vals, gravados, f, exigir)
}

// ValidarExtras expõe a validação de campos extras para outros módulos (ex.: Itens).
func ValidarExtras(ctx context.Context, tx pgx.Tx, entidade string, vals, gravados map[string]any, f apperr.Fields) error {
	return validarExtras(ctx, tx, entidade, vals, gravados, f)
}
