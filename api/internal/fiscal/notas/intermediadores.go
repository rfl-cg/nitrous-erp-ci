package notas

import (
	"context"
	"fmt"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/db"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// ---------- Intermediadores (CV-02, NT 2020.006) ----------

// IntermediadorInput é o cadastro de quem intermedia a venda (marketplace, plataforma de delivery) para o grupo infIntermed da nota.
type IntermediadorInput struct {
	edicao.Precondicao
	Nome       string `json:"nome" minLength:"1" maxLength:"120" doc:"Como aparece na nota (ex.: Mercado Livre)"`
	CNPJ       string `json:"cnpj" doc:"CNPJ do intermediador da transação (14 caracteres; aceita máscara e CNPJ alfanumérico)"`
	IDCadastro string `json:"id_cad_int_tran" minLength:"2" maxLength:"60" doc:"Identificador da empresa cadastrado no intermediador (idCadIntTran), de 2 a 60 caracteres"`
	Canal      string `json:"canal,omitempty" required:"false" maxLength:"40" doc:"Canal de venda vinculado (ex.: mercado_livre, shopee); opcional"`
}

type Intermediador struct {
	ID           uuid.UUID `json:"id"`
	Nome         string    `json:"nome"`
	CNPJ         string    `json:"cnpj"`
	IDCadastro   string    `json:"id_cad_int_tran"`
	Canal        string    `json:"canal"`
	EmNotas      int       `json:"em_notas" doc:"Notas fiscais que usam este intermediador"`
	CriadoEm     time.Time `json:"criado_em"`
	AtualizadoEm time.Time `json:"atualizado_em"`
}

const intermediadorCols = `i.id, i.nome, i.cnpj, i.id_cad_int_tran, i.canal, (SELECT count(*) FROM notas_fiscais n WHERE n.intermediador_id = i.id)::int, i.created_at, i.updated_at`

func lerIntermediador(r pgx.Row) (Intermediador, error) {
	var i Intermediador
	err := r.Scan(&i.ID, &i.Nome, &i.CNPJ, &i.IDCadastro, &i.Canal, &i.EmNotas, &i.CriadoEm, &i.AtualizadoEm)
	return i, err
}

func obterIntermediador(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Intermediador, error) {
	i, err := lerIntermediador(tx.QueryRow(ctx, `SELECT `+intermediadorCols+` FROM fiscal_intermediadores i WHERE i.id = $1`, id))
	if err == pgx.ErrNoRows {
		return i, apperr.NotFound("Intermediador")
	}
	return i, err
}

func (s *Service) ListarIntermediadores(ctx context.Context, lp httpapi.ListParams) (httpapi.Page[Intermediador], error) {
	out := httpapi.Page[Intermediador]{Items: []Intermediador{}}
	if err := podeVerAux(ctx); err != nil {
		return out, err
	}
	j := s.paginar(ctx, lp)
	out.Page, out.PerPage = j.Page, j.Per
	ord := "i.nome " + db.DirecaoDe(lp.Order)
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c := db.NovasCondicoes()
		if err := c.Buscar(ctx, tx, "fiscal_intermediadores i", busca.Colunas{Texto: []string{"i.nome"}, Codigo: []string{"i.cnpj", "i.id_cad_int_tran"}}, lp.Q); err != nil {
			return err
		}
		filtro := " " + c.Clausula()
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM fiscal_intermediadores i`+filtro, c.Args...).Scan(&out.Total); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+intermediadorCols+` FROM fiscal_intermediadores i`+filtro+` ORDER BY `+ord+j.SQL(), c.Args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			i, err := lerIntermediador(rows)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, i)
		}
		return rows.Err()
	})
	return out, err
}

func (s *Service) ObterIntermediador(ctx context.Context, id uuid.UUID) (Intermediador, error) {
	if err := podeVerAux(ctx); err != nil {
		return Intermediador{}, err
	}
	var i Intermediador
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		i, err = obterIntermediador(ctx, tx, id)
		return err
	})
	return i, err
}

func (s *Service) SalvarIntermediador(ctx context.Context, id uuid.UUID, in IntermediadorInput) (Intermediador, error) {
	acao := "fiscal.auxiliares.criar"
	if id != uuid.Nil {
		acao = "fiscal.auxiliares.editar"
	}
	if err := perms.Require(ctx, acao); err != nil {
		return Intermediador{}, err
	}
	in.Nome = strings.TrimSpace(in.Nome)
	in.CNPJ = br.DocCNPJ(in.CNPJ)
	in.IDCadastro = strings.TrimSpace(in.IDCadastro)
	in.Canal = strings.TrimSpace(in.Canal)
	f := apperr.Fields{}
	if in.Nome == "" {
		f.Add("nome", "Informe o nome do intermediador.")
	}
	if !br.ValidCNPJ(in.CNPJ) {
		f.Add("cnpj", "CNPJ do intermediador inválido.")
	}
	if t := utf8.RuneCountInString(in.IDCadastro); t < 2 || t > 60 {
		f.Add("id_cad_int_tran", "O identificador no intermediador deve ter de 2 a 60 caracteres.")
	}
	if err := f.Err(); err != nil {
		return Intermediador{}, err
	}
	var out Intermediador
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		acaoLog := "atualizado"
		if id == uuid.Nil {
			id, acaoLog = uuid.Must(uuid.NewV7()), "criado"
			if _, err := tx.Exec(ctx, `INSERT INTO fiscal_intermediadores (id, tenant_id, nome, cnpj, id_cad_int_tran, canal, created_by) VALUES ($1, app_tenant(), $2, $3, $4, $5, $6)`,
				id, in.Nome, in.CNPJ, in.IDCadastro, in.Canal, authctx.Atual(ctx).AtorID()); err != nil {
				return conflitoIntermediador(err)
			}
		} else {
			if err := edicao.ConferirLinha(ctx, tx, in.Versao, "Intermediador", `SELECT updated_at FROM fiscal_intermediadores WHERE id = $1 FOR UPDATE`, id); err != nil {
				return err
			}
			antes, err := obterIntermediador(ctx, tx, id)
			if err != nil {
				return err
			}
			// Notas já emitidas guardam a própria cópia do CNPJ e do identificador; só os rascunhos seguem o cadastro ao reabrir.
			if _, err := tx.Exec(ctx, `UPDATE fiscal_intermediadores SET nome = $2, cnpj = $3, id_cad_int_tran = $4, canal = $5 WHERE id = $1`, id, in.Nome, in.CNPJ, in.IDCadastro, in.Canal); err != nil {
				return conflitoIntermediador(err)
			}
			if antes.CNPJ != in.CNPJ || antes.IDCadastro != in.IDCadastro {
				if _, err := tx.Exec(ctx, `UPDATE notas_fiscais SET intermediador_cnpj = $2, id_cad_int_tran = $3 WHERE intermediador_id = $1 AND status IN ('rascunho','rejeitada')`, id, in.CNPJ, in.IDCadastro); err != nil {
					return err
				}
			}
		}
		if err := audit.Log(ctx, tx, "fiscal_intermediador", id, acaoLog, map[string]any{"nome": in.Nome, "cnpj": in.CNPJ}); err != nil {
			return err
		}
		var err error
		out, err = obterIntermediador(ctx, tx, id)
		return err
	})
	return out, err
}

func conflitoIntermediador(err error) error {
	if e := db.UnicaEmCampo(err, "cnpj", "Já existe um intermediador com este CNPJ e este identificador.", "fiscal_intermediadores_cnpj_id"); e != err {
		return e
	}
	return db.ConflitoEmCampo(err, "nome", "Já existe um intermediador com este nome.")
}

func (s *Service) ExcluirIntermediador(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, "fiscal.auxiliares.excluir"); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		i, err := obterIntermediador(ctx, tx, id)
		if err != nil {
			return err
		}
		if i.EmNotas > 0 {
			return apperr.Conflict("Este intermediador está em " + texto.Plural(i.EmNotas, "nota fiscal", "notas fiscais") + " e não pode ser excluído.")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM fiscal_intermediadores WHERE id = $1`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "fiscal_intermediador", id, "excluido", map[string]any{"nome": i.Nome})
	})
}

// ---------- Intermediador na nota ----------

// presencaComIndicador diz se o tipo de atendimento (indPres) admite indIntermed: 1, 2, 3, 4 e 9. Em 0 (não se aplica) e 5
// (presencial fora do estabelecimento) a SEFAZ proíbe o campo (B25c-20, rejeição 435).
func presencaComIndicador(p int) bool { return p == 1 || p == 2 || p == 3 || p == 4 || p == 9 }

// indIntermedPadrao é o valor assumido quando a pessoa não informou o indicador: 0, «sem intermediador (site ou plataforma própria)»,
// porque a B25c-10 (rejeição 434) exige indIntermed em nota de saída (tpNF 1) normal (finNFe 1) com indPres 1, 2, 3, 4 ou 9, salvo
// quando todos os itens têm CFOP da lista de exceção. Marketplace precisa ser escolhido na nota.
func indIntermedPadrao(presenca, tipoOperacao, finalidade int, cfops []string) *int {
	if !presencaComIndicador(presenca) || tipoOperacao != 1 || finalidade != 1 {
		return nil
	}
	todosExcecao := len(cfops) > 0
	for _, c := range cfops {
		if !fiscal.CFOPSemIndicadorIntermediador(c) {
			todosExcecao = false
			break
		}
	}
	if todosExcecao {
		return nil
	}
	zero := 0
	return &zero
}

func cfopsDosItens(itens []NotaItem) []string {
	out := make([]string, 0, len(itens))
	for _, it := range itens {
		out = append(out, it.CFOP)
	}
	return out
}

// aplicarIntermediador confere e preenche o indicador de intermediador da nota (NT 2020.006) a partir da entrada. Erros de combinação
// incoerente voltam como 422 nos campos ind_intermed, intermediador_id e id_cad_int_tran.
func (s *Service) aplicarIntermediador(ctx context.Context, tx pgx.Tx, f apperr.Fields, n *NotaFiscal, in NotaInput) error {
	ind := in.IndIntermed
	if ind == nil && in.IntermediadorID != nil {
		um := 1
		ind = &um
	}
	if ind == nil {
		if in.IDCadIntTran != "" {
			f.Add("id_cad_int_tran", "O identificador no intermediador só vale com indicador de intermediador 1.")
		}
		return nil // o padrão (indIntermed 0) entra depois dos itens, porque depende dos CFOP
	}
	if *ind != 0 && *ind != 1 {
		f.Add("ind_intermed", "Use 0 (operação sem intermediador) ou 1 (operação em site ou plataforma de terceiros).")
		return nil
	}
	if !presencaComIndicador(n.Presenca) {
		f.Add("ind_intermed", "O indicador de intermediador não se aplica quando o atendimento é «não se aplica» ou «presencial, fora do estabelecimento»; o atendimento desta nota é "+atendimentoRotulo(n.Presenca)+".")
		return nil
	}
	n.IndIntermed = ind
	if *ind == 0 {
		if in.IntermediadorID != nil {
			f.Add("intermediador_id", "Operação sem intermediador (indicador 0) não admite intermediador.")
		}
		if in.IDCadIntTran != "" {
			f.Add("id_cad_int_tran", "Operação sem intermediador (indicador 0) não admite identificador de intermediador.")
		}
		return nil
	}
	if in.IntermediadorID == nil {
		f.Add("intermediador_id", "Escolha o intermediador da operação (indicador 1).")
		return nil
	}
	cad, err := obterIntermediador(ctx, tx, *in.IntermediadorID)
	if err != nil {
		if e, ok := apperr.As(err); ok && e.Kind == apperr.KindNotFound {
			f.Add("intermediador_id", "Intermediador não encontrado.")
			return nil
		}
		return err
	}
	n.IntermediadorID, n.IntermediadorNome, n.IntermediadorCNPJ, n.IDCadIntTran = &cad.ID, cad.Nome, cad.CNPJ, cad.IDCadastro
	if id := strings.TrimSpace(in.IDCadIntTran); id != "" {
		if t := utf8.RuneCountInString(id); t < 2 || t > 60 {
			f.Add("id_cad_int_tran", "O identificador no intermediador deve ter de 2 a 60 caracteres.")
			return nil
		}
		n.IDCadIntTran = id
	}
	return nil
}

func atendimentoRotulo(p int) string {
	switch p {
	case 0:
		return "«não se aplica»"
	case 1:
		return "«presencial»"
	case 5:
		return "«presencial, fora do estabelecimento»"
	}
	return fmt.Sprint(p)
}
