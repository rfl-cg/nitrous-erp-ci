package preferencias

// UX-04: visões salvas das listas (filtros, colunas visíveis e ordem), pessoais ou compartilhadas com a equipe.
// Moram no pacote das preferências de tela: mesma sessão da pessoa (sem chave de API) e a visão padrão de cada
// pessoa é a chave «visoes_padrao» de usuario_preferencias_ui. O conteúdo da visão é opaco para o servidor, mas de
// formato fechado e limitado (nada de JSON livre): quem sabe aplicar é a tela.

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// PermCompartilharVisoes deixa tornar uma visão visível à equipe (ver a visão compartilhada só exige ver a lista).
const PermCompartilharVisoes = "visoes.compartilhar"

// maxVisoesPorPessoa limita as visões de uma pessoa em cada lista (o conteúdo de cada uma já é limitado).
const maxVisoesPorPessoa = 50

// telasVisao é a lista fechada de listas com visões salvas, com a permissão de ver cada uma.
var telasVisao = map[string]string{
	"orcamentos":   "vendas.orcamentos.ver",
	"vendas":       "vendas.vendas.ver",
	"clientes":     "cadastros.clientes.ver",
	"fornecedores": "cadastros.fornecedores.ver",
	"produtos":     "itens.produtos.ver",
	"pagar":        "financeiro.pagar.ver",
	"receber":      "financeiro.receber.ver",
	"notas":        "fiscal.notas.ver",
}

var (
	reChaveVisao  = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)
	reColunaVisao = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,40}$`)
)

// OrdemVisao é a ordenação salva (campo e sentido, como o contrato das listas).
type OrdemVisao struct {
	Campo   string `json:"campo" maxLength:"40" doc:"Campo de ordenação da lista (o mesmo de «sort»)"`
	Sentido string `json:"sentido" enum:"asc,desc"`
}

// ConfigVisaoLista é o que uma visão guarda: valores de filtro por nome, colunas visíveis e ordem.
type ConfigVisaoLista struct {
	Filtros map[string]string `json:"filtros" doc:"Filtros da lista: nome do filtro → valor em texto (até 40 filtros, valor até 200 caracteres)"`
	Colunas []string          `json:"colunas" maxItems:"100" doc:"Colunas visíveis, na ordem (até 100); vazio: as colunas padrão da lista"`
	Ordem   *OrdemVisao       `json:"ordem,omitempty" doc:"Ausente = a ordem padrão da lista"`
}

// VisaoLista é uma visão salva.
type VisaoLista struct {
	ID            uuid.UUID        `json:"id"`
	Tela          string           `json:"tela"`
	Nome          string           `json:"nome"`
	Config        ConfigVisaoLista `json:"config"`
	Compartilhada bool             `json:"compartilhada" doc:"true: a equipe vê (somente leitura)"`
	Minha         bool             `json:"minha" doc:"true: é sua; apenas o dono altera ou exclui"`
	Dono          string           `json:"dono" doc:"Nome do criador"`
	AtualizadoEm  time.Time        `json:"atualizado_em"`
}

// VisaoListaIn é o corpo de criar e de trocar uma visão.
type VisaoListaIn struct {
	Tela          string           `json:"tela" enum:"orcamentos,vendas,clientes,fornecedores,produtos,pagar,receber,notas" doc:"Lista (aplica-se apenas na criação)"`
	Nome          string           `json:"nome" minLength:"1" maxLength:"60"`
	Config        ConfigVisaoLista `json:"config"`
	Compartilhada bool             `json:"compartilhada" doc:"Exige a permissão visoes.compartilhar"`
}

func exigirTela(ctx context.Context, tela string) error {
	p, ok := telasVisao[tela]
	if !ok {
		return apperr.Invalid(apperr.Fields{"tela": "Lista sem visões salvas."})
	}
	return perms.Require(ctx, p)
}

func validarConfigVisao(c *ConfigVisaoLista) error {
	f := apperr.Fields{}
	if len(c.Filtros) > 40 {
		f.Add("config.filtros", "No máximo 40 filtros.")
	}
	for k, v := range c.Filtros {
		if !reChaveVisao.MatchString(k) {
			f.Add("config.filtros", "Nome de filtro inválido: «"+k+"».")
			break
		}
		if utf8.RuneCountInString(v) > 200 {
			f.Add("config.filtros", "Valor do filtro «"+k+"» excede 200 caracteres.")
			break
		}
	}
	texto.CabeLista(f, "config.colunas", len(c.Colunas), texto.MaxColunas, "A lista de colunas")
	for _, col := range c.Colunas {
		if !reColunaVisao.MatchString(col) {
			f.Add("config.colunas", "Coluna inválida: «"+col+"».")
			break
		}
	}
	if c.Ordem != nil {
		if !reColunaVisao.MatchString(c.Ordem.Campo) {
			f.Add("config.ordem", "Campo de ordem inválido.")
		}
		if c.Ordem.Sentido != "asc" && c.Ordem.Sentido != "desc" {
			f.Add("config.ordem", "Sentido: asc ou desc.")
		}
	}
	if len(f) > 0 {
		return apperr.Invalid(f)
	}
	if c.Filtros == nil {
		c.Filtros = map[string]string{}
	}
	if c.Colunas == nil {
		c.Colunas = []string{}
	}
	return nil
}

func normalizarNomeVisao(nome string) (string, error) {
	n := strings.TrimSpace(nome)
	if n == "" || utf8.RuneCountInString(n) > 60 {
		return "", apperr.Invalid(apperr.Fields{"nome": "Informe um nome de 1 a 60 caracteres."})
	}
	return n, nil
}

const colunasVisao = `v.id, v.tela, v.nome, v.config, v.compartilhada, v.user_id = $1, coalesce(u.nome, ''), v.atualizado_em`

func lerVisao(row pgx.Row) (VisaoLista, error) {
	var v VisaoLista
	var cfg []byte
	if err := row.Scan(&v.ID, &v.Tela, &v.Nome, &cfg, &v.Compartilhada, &v.Minha, &v.Dono, &v.AtualizadoEm); err != nil {
		return v, err
	}
	return v, json.Unmarshal(cfg, &v.Config)
}

// ListarVisoes devolve as visões da lista visíveis à pessoa: as dela e as compartilhadas pela equipe.
func (s *Service) ListarVisoes(ctx context.Context, tela string) ([]VisaoLista, error) {
	if authctx.Atual(ctx).Suporte != nil { // CD-17: o suporte usa a lista padrão, sem as visões de quem está na empresa
		return []VisaoLista{}, nil
	}
	user, err := pessoa(ctx)
	if err != nil {
		return nil, err
	}
	if err := exigirTela(ctx, tela); err != nil {
		return nil, err
	}
	out := []VisaoLista{}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+colunasVisao+` FROM visoes_lista v JOIN users u ON u.id = v.user_id
			WHERE v.tela = $2 AND (v.user_id = $1 OR v.compartilhada) ORDER BY v.user_id <> $1, lower(v.nome), v.id`, user, tela)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			v, err := lerVisao(rows)
			if err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return out, err
}

func conflitoNomeVisao(err error) error {
	return db.UnicaEmConflito(err, "Você já tem uma visão com esse nome nesta lista.", "visoes_lista_nome_uq")
}

// CriarVisao salva uma visão nova da pessoa.
func (s *Service) CriarVisao(ctx context.Context, in VisaoListaIn) (VisaoLista, error) {
	user, err := pessoa(ctx)
	if err != nil {
		return VisaoLista{}, err
	}
	if err := exigirTela(ctx, in.Tela); err != nil {
		return VisaoLista{}, err
	}
	if in.Compartilhada {
		if err := perms.Require(ctx, PermCompartilharVisoes); err != nil {
			return VisaoLista{}, err
		}
	}
	nome, err := normalizarNomeVisao(in.Nome)
	if err != nil {
		return VisaoLista{}, err
	}
	if err := validarConfigVisao(&in.Config); err != nil {
		return VisaoLista{}, err
	}
	cfg, _ := json.Marshal(in.Config)
	id := uuid.Must(uuid.NewV7())
	var out VisaoLista
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var qtd int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM visoes_lista WHERE user_id = $1 AND tela = $2`, user, in.Tela).Scan(&qtd); err != nil {
			return err
		}
		if qtd >= maxVisoesPorPessoa {
			return apperr.Invalid(apperr.Fields{"nome": "Você já tem 50 visões nesta lista. Exclua uma delas para salvar outra."})
		}
		if _, err := tx.Exec(ctx, `INSERT INTO visoes_lista (id, tenant_id, user_id, tela, nome, config, compartilhada)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6)`, id, user, in.Tela, nome, string(cfg), in.Compartilhada); err != nil {
			return conflitoNomeVisao(err)
		}
		var e error
		out, e = lerVisao(tx.QueryRow(ctx, `SELECT `+colunasVisao+` FROM visoes_lista v JOIN users u ON u.id = v.user_id WHERE v.id = $2`, user, id))
		return e
	})
	return out, err
}

// donaDaVisao carrega a tela e a dona; visão de outra pessoa não é alterável, e uma alheia e privada nem existe para quem pergunta.
func donaDaVisao(ctx context.Context, tx pgx.Tx, user, id uuid.UUID) (tela string, err error) {
	var dono uuid.UUID
	var comp bool
	if e := tx.QueryRow(ctx, `SELECT tela, user_id, compartilhada FROM visoes_lista WHERE id = $1`, id).Scan(&tela, &dono, &comp); e != nil {
		if e == pgx.ErrNoRows {
			return "", apperr.NotFound("Visão")
		}
		return "", e
	}
	if dono != user {
		if !comp {
			return "", apperr.NotFound("Visão")
		}
		return "", apperr.Forbidden("Somente o autor da visão pode alterá-la ou excluí-la.")
	}
	return tela, nil
}

// SalvarVisao troca o nome, o conteúdo e o compartilhamento de uma visão da pessoa.
func (s *Service) SalvarVisao(ctx context.Context, id uuid.UUID, in VisaoListaIn) (VisaoLista, error) {
	user, err := pessoa(ctx)
	if err != nil {
		return VisaoLista{}, err
	}
	nome, err := normalizarNomeVisao(in.Nome)
	if err != nil {
		return VisaoLista{}, err
	}
	if err := validarConfigVisao(&in.Config); err != nil {
		return VisaoLista{}, err
	}
	cfg, _ := json.Marshal(in.Config)
	var out VisaoLista
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		tela, err := donaDaVisao(ctx, tx, user, id)
		if err != nil {
			return err
		}
		if err := exigirTela(ctx, tela); err != nil {
			return err
		}
		if in.Compartilhada {
			if err := perms.Require(ctx, PermCompartilharVisoes); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE visoes_lista SET nome = $2, config = $3, compartilhada = $4, atualizado_em = now() WHERE id = $1`,
			id, nome, string(cfg), in.Compartilhada); err != nil {
			return conflitoNomeVisao(err)
		}
		var e error
		out, e = lerVisao(tx.QueryRow(ctx, `SELECT `+colunasVisao+` FROM visoes_lista v JOIN users u ON u.id = v.user_id WHERE v.id = $2`, user, id))
		return e
	})
	return out, err
}

// ApagarVisao remove uma visão da pessoa.
func (s *Service) ApagarVisao(ctx context.Context, id uuid.UUID) error {
	user, err := pessoa(ctx)
	if err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		tela, err := donaDaVisao(ctx, tx, user, id)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM visoes_lista WHERE id = $1`, id); err != nil {
			return err
		}
		// a visão apagada deixa de ser o padrão da dona (as outras pessoas ignoram o id que sumiu)
		_, err = tx.Exec(ctx, `UPDATE usuario_preferencias_ui SET valor = jsonb_set(valor, '{telas}', (valor->'telas') - $2::text), atualizado_em = now()
			WHERE user_id = $1 AND chave = 'visoes_padrao' AND valor->'telas'->>$2 = $3`, user, tela, id.String())
		return err
	})
}
