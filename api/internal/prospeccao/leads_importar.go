package prospeccao

// CRM-G10: importação de leads por planilha. Mesmo assistente de Cadastros e Itens (enviar → ligar colunas → conferir → importar):
// o motor é `importacao.Repo` (tabela `importacoes`), a leitura e as sugestões de coluna são as de `cadastros`. Cada linha entra por
// `registrarLead`, como o formulário e o WhatsApp; telefone ou e-mail repetido é mesclado na ficha que já existe.

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/importacao"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/planilha"
)

// EntidadeImportacaoLead identifica a importação na tabela `importacoes`.
const EntidadeImportacaoLead = "lead"

var camposImportLead = []struct {
	cadastros.CampoImport
	sinonimos []string
}{
	{cadastros.CampoImport{Chave: "nome", Nome: "Nome"}, []string{"nome", "nome fantasia", "fantasia", "cliente", "contato", "empresa", "lead", "razao social"}},
	{cadastros.CampoImport{Chave: "telefone", Nome: "Telefone / WhatsApp"}, []string{"telefone", "fone", "tel", "celular", "cel", "whatsapp", "telefone celular"}},
	{cadastros.CampoImport{Chave: "email", Nome: "E-mail"}, []string{"email", "e-mail", "e mail", "correio"}},
	{cadastros.CampoImport{Chave: "cidade", Nome: "Cidade"}, []string{"cidade", "municipio"}},
	{cadastros.CampoImport{Chave: "uf", Nome: "UF"}, []string{"uf", "estado"}},
	{cadastros.CampoImport{Chave: "bairro", Nome: "Bairro"}, []string{"bairro"}},
	{cadastros.CampoImport{Chave: "mensagem", Nome: "Recado / observação"}, []string{"mensagem", "recado", "observacao", "observacoes", "obs", "interesse"}},
}

func camposLead() []cadastros.CampoImport {
	out := make([]cadastros.CampoImport, 0, len(camposImportLead))
	for _, c := range camposImportLead {
		out = append(out, c.CampoImport)
	}
	return out
}

func sugerirMapeamentoLead(colunas []string) map[string]string {
	campos := make([]cadastros.CampoComSinonimos, 0, len(camposImportLead))
	for _, c := range camposImportLead {
		campos = append(campos, cadastros.CampoComSinonimos{Chave: c.Chave, Sinonimos: c.sinonimos})
	}
	return cadastros.SugerirMapeamento(colunas, campos, func(string) bool { return true })
}

// PreviaLeads é a conferência da planilha antes de importar.
type PreviaLeads struct {
	Total     int                `json:"total"`
	Validas   int                `json:"validas"`
	Invalidas int                `json:"invalidas"`
	Linhas    []LinhaPreviaLeads `json:"linhas"`
}

// LinhaPreviaLeads é uma linha da conferência.
type LinhaPreviaLeads struct {
	Linha    int      `json:"linha"`
	Nome     string   `json:"nome"`
	Telefone string   `json:"telefone" sensivel:"contato"`
	Email    string   `json:"email" sensivel:"contato"`
	Cidade   string   `json:"cidade"`
	Valida   bool     `json:"valida"`
	Erros    []string `json:"erros"`
}

func (s *Service) IniciarImportacaoLeads(ctx context.Context, arquivo string, data []byte) (cadastros.Importacao, error) {
	if err := perms.Require(ctx, PermEditar); err != nil {
		return cadastros.Importacao{}, err
	}
	if err := cadastros.ConferirTamanhoImportacao(data); err != nil {
		return cadastros.Importacao{}, err
	}
	rows, err := cadastros.LerPlanilha(arquivo, data)
	if err != nil {
		return cadastros.Importacao{}, err
	}
	imp := cadastros.Importacao{ID: uuid.Must(uuid.NewV7()), Entidade: EntidadeImportacaoLead, Arquivo: arquivo, Status: importacao.StatusMapeamento, Colunas: rows[0],
		Mapeamento: sugerirMapeamentoLead(rows[0]), Campos: camposLead(), Total: len(rows) - 1, Erros: []cadastros.LinhaErro{}, CriadoEm: time.Now()}
	imp.Amostra = rows[1:min(len(rows), 6)]
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		return importacao.Repo{}.Criar(ctx, tx, importacao.Rascunho{ID: imp.ID, Entidade: imp.Entidade, Arquivo: arquivo, Colunas: imp.Colunas,
			Mapeamento: imp.Mapeamento, Linhas: rows[1:], Total: imp.Total})
	})
	return imp, err
}

func carregarImportacaoLeads(ctx context.Context, tx pgx.Tx, id uuid.UUID) (cadastros.Importacao, [][]string, error) {
	if err := perms.Require(ctx, PermEditar); err != nil { // 403 antes de achar a importação: quem não pode não descobre ids
		return cadastros.Importacao{}, nil, err
	}
	reg, err := importacao.Repo{}.Ler(ctx, tx, id, func(entidade string) error {
		if entidade != EntidadeImportacaoLead {
			return apperr.NotFound("Importação")
		}
		return perms.Require(ctx, PermEditar)
	})
	if err != nil {
		return reg.Importacao, nil, err
	}
	imp := reg.Importacao
	imp.Campos = camposLead()
	imp.Amostra = reg.Linhas[:min(len(reg.Linhas), 5)]
	return imp, reg.Linhas, nil
}

// leadDaLinha lê a linha pelo mapeamento (coluna da planilha → campo do lead).
func leadDaLinha(colunas []string, mapa map[string]string, row []string) Lead {
	v := map[string]string{}
	for i, col := range colunas {
		if campo, ok := mapa[col]; ok && campo != "" && i < len(row) {
			v[campo] = strings.TrimSpace(row[i])
		}
	}
	return Lead{Origem: OrigemPlanilha, Nome: v["nome"], Telefone: v["telefone"], Email: v["email"], Cidade: v["cidade"], UF: v["uf"], Bairro: v["bairro"], Mensagem: v["mensagem"]}
}

func conferirLeads(imp cadastros.Importacao, rows [][]string) (PreviaLeads, []*Lead) {
	p := PreviaLeads{Total: len(rows), Linhas: []LinhaPreviaLeads{}}
	out := make([]*Lead, len(rows))
	vistos := map[string]int{}
	for i, row := range rows {
		l := leadDaLinha(imp.Colunas, imp.Mapeamento, row)
		campos := l.limpar()
		erros := []string{}
		for _, campo := range slices.Sorted(maps.Keys(campos)) {
			erros = append(erros, campos[campo])
		}
		for _, chave := range chavesDoLead(l) {
			if prev, dup := vistos[chave]; dup {
				erros = append(erros, fmt.Sprintf("Contato repetido na planilha (linha %d).", prev))
				break
			}
		}
		for _, chave := range chavesDoLead(l) {
			vistos[chave] = i + 2
		}
		linha := LinhaPreviaLeads{Linha: i + 2, Nome: l.Nome, Telefone: l.Telefone, Email: l.Email, Cidade: l.Cidade, Valida: len(erros) == 0, Erros: erros}
		if linha.Valida {
			p.Validas++
			out[i] = &l
		} else {
			p.Invalidas++
		}
		p.Linhas = append(p.Linhas, linha)
	}
	return p, out
}

// chavesDoLead são as chaves de repetição dentro da planilha (as mesmas da conferência com o banco).
func chavesDoLead(l Lead) []string {
	var out []string
	if fim, _ := foneChave(l.Telefone); fim != "" {
		out = append(out, "f:"+fim)
	}
	if l.Email != "" {
		out = append(out, "e:"+l.Email)
	}
	return out
}

func (s *Service) MapearImportacaoLeads(ctx context.Context, id uuid.UUID, mapa map[string]string) (PreviaLeads, error) {
	var prev PreviaLeads
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		imp, rows, err := carregarImportacaoLeads(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := importacao.ExigirMapeamento(imp.Status); err != nil {
			return err
		}
		limpo, err := planilha.LimparMapeamento(mapa, planilha.RegrasMapeamento{
			Obrigatorios: []planilha.Obrigatorio{{Qualquer: []string{"nome"}, Rotulo: "Nome"}, {Qualquer: []string{"telefone", "email"}, Rotulo: "Telefone ou e-mail"}},
		})
		if err != nil {
			return err
		}
		imp.Mapeamento = limpo
		if err := (importacao.Repo{}).GravarMapeamento(ctx, tx, id, limpo); err != nil {
			return err
		}
		prev, _ = conferirLeads(imp, rows)
		return nil
	})
	return prev, err
}

func (s *Service) ConfirmarImportacaoLeads(ctx context.Context, id uuid.UUID) (cadastros.Importacao, error) {
	var out cadastros.Importacao
	var leads []*Lead
	var prev PreviaLeads
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		imp, rows, err := carregarImportacaoLeads(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := importacao.ExigirMapeamento(imp.Status); err != nil {
			return err
		}
		prev, leads = conferirLeads(imp, rows)
		return nil
	})
	if err != nil {
		return out, err
	}
	var loja uuid.UUID
	if err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		loja, err = lojaDosLeads(ctx, tx)
		return err
	}); err != nil {
		return out, err
	}
	erros := []cadastros.LinhaErro{}
	ok := 0
	for i, l := range prev.Linhas {
		if !l.Valida {
			erros = append(erros, cadastros.LinhaErro{Linha: l.Linha, Nome: l.Nome, Erros: l.Erros})
			continue
		}
		lead := *leads[i]
		lead.LojaID, lead.Ator = loja, usuario(ctx)
		// cada linha em sua transação: uma com problema não derruba as outras
		err := s.db.Tx(ctx, func(tx pgx.Tx) error {
			if err := perms.RequireLoja(ctx, tx, loja); err != nil {
				return err
			}
			_, err := s.registrarLead(ctx, tx, lead)
			return err
		})
		if err != nil {
			erros = append(erros, cadastros.LinhaErro{Linha: l.Linha, Nome: l.Nome, Erros: cadastros.Mensagens(err)})
			continue
		}
		ok++
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := (importacao.Repo{}).Concluir(ctx, tx, id, ok, erros); err != nil {
			return err
		}
		var err error
		out, _, err = carregarImportacaoLeads(ctx, tx, id)
		return err
	})
	return out, err
}

func (s *Service) ObterImportacaoLeads(ctx context.Context, id uuid.UUID) (cadastros.Importacao, error) {
	var out cadastros.Importacao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, _, err = carregarImportacaoLeads(perms.SemPlano(ctx), tx, id)
		return err
	})
	return out, err
}

func (s *Service) HistoricoImportacoesLeads(ctx context.Context) ([]cadastros.Importacao, error) {
	if err := perms.Require(perms.SemPlano(ctx), PermEditar); err != nil {
		return nil, err
	}
	var out []cadastros.Importacao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = importacao.Repo{}.Listar(ctx, tx, EntidadeImportacaoLead, 50)
		return err
	})
	if out == nil {
		out = []cadastros.Importacao{}
	}
	return out, err
}

func (s *Service) ModeloPlanilhaLeads(ctx context.Context) ([]byte, string, error) {
	if err := perms.Require(perms.SemPlano(ctx), PermEditar); err != nil {
		return nil, "", err
	}
	header := []string{"Nome", "Telefone", "E-mail", "Cidade", "UF", "Bairro", "Recado"}
	ex := [][]string{
		{"Mercadinho Bom Preço", "(75) 3221-6181", "compras@bompreco.nitrous.test", "Feira de Santana", "BA", "Centro", "Quer tabela de atacado"},
		{"Ana Paula Ribeiro", "(75) 99104-9960", "ana@nitrous.test", "Salvador", "BA", "Pituba", ""},
	}
	b, err := planilha.ToXLSX("Leads", header, ex)
	return b, "modelo-leads.xlsx", err
}
