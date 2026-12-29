// Package importacao é o motor comum da tabela `importacoes`: o rascunho de uma importação de planilha («sobe, mapeia as colunas,
// confere, importa») que cadastros (clientes, fornecedores, transportadoras), itens (produtos, serviços) e financeiro (lançamentos)
// gravam e leem do mesmo jeito (DUP-151). O Repo faz só SQL: permissão (`importar`) e a conversão de `entidade` para o tipo do módulo
// ficam em cada módulo. Gravar o mapeamento e concluir também são do Repo (DUP-222); só o financeiro segue com UPDATE próprio, o de
// andamento por chave (`criados`), que os outros módulos não têm.
package importacao

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
)

// CampoImport é um campo do cadastro que uma coluna da planilha pode receber.
type CampoImport struct {
	Chave string `json:"chave"`
	Nome  string `json:"nome"`
}

// LinhaErro é o motivo de uma linha da planilha não ter sido importada.
type LinhaErro struct {
	Linha int      `json:"linha"`
	Nome  string   `json:"nome"`
	Erros []string `json:"erros"`
}

// Importacao é a resposta de HTTP/MCP dos três módulos (o schema OpenAPI «Importacao»).
type Importacao struct {
	ID         uuid.UUID         `json:"id"`
	Entidade   string            `json:"entidade"`
	Arquivo    string            `json:"arquivo"`
	Status     string            `json:"status" enum:"mapeamento,importando,concluida,erro"`
	Colunas    []string          `json:"colunas"`
	Mapeamento map[string]string `json:"mapeamento" doc:"coluna da planilha -> campo do cadastro"`
	Campos     []CampoImport     `json:"campos" doc:"Campos disponíveis para mapear"`
	Amostra    [][]string        `json:"amostra"`
	Total      int               `json:"total"`
	Importados int               `json:"importados"`
	// Processadas e TotalDocumentos: importação em partes (pedidos, V-02b): documentos já processados e documentos da planilha.
	Processadas     int         `json:"processadas" doc:"Importação em partes (pedidos): documentos já processados"`
	TotalDocumentos int         `json:"total_documentos" doc:"Importação em partes (pedidos): documentos da planilha"`
	Erros           []LinhaErro `json:"erros"`
	CriadoEm        time.Time   `json:"criado_em"`
	ConcluidaEm     *time.Time  `json:"concluida_em,omitempty"`
}

// Rascunho é o que a importação grava ao subir a planilha (status «mapeamento»). Linhas são as linhas de dados, sem o cabeçalho.
type Rascunho struct {
	ID         uuid.UUID
	Entidade   string
	Arquivo    string
	Colunas    []string
	Mapeamento map[string]string
	Linhas     [][]string
	Total      int
}

// Registro é uma importação lida do banco: a Importacao (sem Campos nem Amostra, que o módulo preenche) e as linhas ainda não importadas.
type Registro struct {
	Importacao
	Linhas [][]string
	Opcoes []byte // escolhas do assistente (JSON do módulo); só a importação em partes (pedidos) usa
}

// Repo lê e grava `importacoes` dentro da transação da empresa (RLS: só enxerga a empresa do tx).
type Repo struct{}

// Criar grava o rascunho; o criador é o ator da requisição.
func (Repo) Criar(ctx context.Context, tx pgx.Tx, r Rascunho) error {
	linhas, err := json.Marshal(r.Linhas)
	if err != nil {
		return err
	}
	mapa, err := json.Marshal(r.Mapeamento)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO importacoes (id, tenant_id, entidade, arquivo, status, colunas, mapeamento, linhas, total, created_by)
		VALUES ($1, app_tenant(), $2, $3, $9, $4, $5, $6, $7, $8)`,
		r.ID, r.Entidade, r.Arquivo, r.Colunas, mapa, linhas, r.Total, authctx.Atual(ctx).AtorID(), StatusMapeamento)
	return err
}

// GravarMapeamento guarda o mapeamento (coluna da planilha → campo) escolhido pelo usuário. O erro volta: não há mapeamento
// «meio gravado» que o módulo possa ignorar.
func (Repo) GravarMapeamento(ctx context.Context, tx pgx.Tx, id uuid.UUID, mapa map[string]string) error {
	b, err := json.Marshal(mapa)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE importacoes SET mapeamento = $2 WHERE id = $1`, id, b)
	return err
}

// Concluir fecha a importação: estado «concluida», quantas linhas entraram, os erros das que não entraram e a data. As linhas da
// planilha são descartadas (`linhas = '[]'`), já não servem. Erros nil grava a lista vazia, nunca `null`. O financeiro não usa este
// método: ele conta as linhas por `criados` (retomada de uma importação interrompida) e conclui com o UPDATE dele.
func (Repo) Concluir(ctx context.Context, tx pgx.Tx, id uuid.UUID, importados int, erros []LinhaErro) error {
	if erros == nil {
		erros = []LinhaErro{}
	}
	eb, err := json.Marshal(erros)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE importacoes SET status = $4, importados = $2, erros = $3, linhas = '[]', concluida_at = now() WHERE id = $1`,
		id, importados, eb, StatusConcluida)
	return err
}

// Ler devolve a importação. Id que não existe é «Importação não encontrada». autoriza, se não for nil, recebe a entidade lida antes
// de qualquer JSON ser decodificado e decide se o módulo aceita aquela importação: o erro dele (não encontrada para entidade de outro
// módulo, ou falta de permissão) sai antes de um JSON ilegível, como era em cada módulo. Aqui o JSON é estrito (ROB-53): jsonb
// ilegível devolve erro em vez de seguir com dado perdido; a lista, ao contrário, perdoa linha a linha.
func (Repo) Ler(ctx context.Context, tx pgx.Tx, id uuid.UUID, autoriza func(entidade string) error) (Registro, error) {
	var reg Registro
	var mapa, linhas, erros []byte
	err := tx.QueryRow(ctx, `SELECT id, entidade, arquivo, status, colunas, mapeamento, linhas, total, importados, erros, created_at, concluida_at, processadas, total_documentos, opcoes FROM importacoes WHERE id = $1`, id).
		Scan(&reg.ID, &reg.Entidade, &reg.Arquivo, &reg.Status, &reg.Colunas, &mapa, &linhas, &reg.Total, &reg.Importados, &erros, &reg.CriadoEm, &reg.ConcluidaEm, &reg.Processadas, &reg.TotalDocumentos, &reg.Opcoes)
	if err == pgx.ErrNoRows {
		return reg, apperr.NotFound("Importação")
	}
	if err != nil {
		return reg, err
	}
	if autoriza != nil {
		if err := autoriza(reg.Entidade); err != nil {
			return reg, err
		}
	}
	for _, c := range []struct {
		raw     []byte
		destino any
		onde    string
	}{
		{mapa, &reg.Mapeamento, "importacoes.mapeamento"},
		{linhas, &reg.Linhas, "importacoes.linhas"},
		{erros, &reg.Erros, "importacoes.erros"},
	} {
		if err := db.DecodificarJSON(c.raw, c.destino, c.onde); err != nil {
			return reg, err
		}
	}
	if reg.Erros == nil {
		reg.Erros = []LinhaErro{}
	}
	return reg, nil
}

// Listar devolve as últimas importações da entidade (mais novas primeiro), no máximo limite. Nunca devolve nil. Uma linha cujo
// `erros` não decodifica aparece com a lista vazia e um aviso no log: o histórico não esconde as outras (ROB-53). Colunas, Mapeamento,
// Campos e Amostra voltam vazios (não nulos), como o histórico sempre respondeu.
func (Repo) Listar(ctx context.Context, tx pgx.Tx, entidade string, limite int) ([]Importacao, error) {
	rows, err := tx.Query(ctx, `SELECT id, entidade, arquivo, status, total, importados, erros, created_at, concluida_at, processadas, total_documentos FROM importacoes WHERE entidade = $1 ORDER BY created_at DESC LIMIT $2`, entidade, limite)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Importacao, error) {
		var i Importacao
		var erros []byte
		err := r.Scan(&i.ID, &i.Entidade, &i.Arquivo, &i.Status, &i.Total, &i.Importados, &erros, &i.CriadoEm, &i.ConcluidaEm, &i.Processadas, &i.TotalDocumentos)
		if err == nil {
			db.DecodificarJSONOuVazio(ctx, erros, &i.Erros, "importacoes.erros")
		}
		if i.Erros == nil {
			i.Erros = []LinhaErro{}
		}
		i.Colunas, i.Mapeamento, i.Campos, i.Amostra = []string{}, map[string]string{}, []CampoImport{}, [][]string{}
		return i, err
	})
	if out == nil {
		out = []Importacao{}
	}
	return out, err
}

// Travar segura a linha da importação até o fim da transação: duas confirmações ao mesmo tempo se serializam (importação em partes).
func (Repo) Travar(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	_, err := tx.Exec(ctx, `SELECT 1 FROM importacoes WHERE id = $1 FOR UPDATE`, id)
	return err
}

// EmAndamento diz se há importação da entidade pela metade (estado «importando»).
func (Repo) EmAndamento(ctx context.Context, tx pgx.Tx, entidade string) (bool, error) {
	var n int
	err := tx.QueryRow(ctx, `SELECT count(*) FROM importacoes WHERE entidade = $1 AND status = $2`, entidade, StatusImportando).Scan(&n)
	return n > 0, err
}

// GravarConferencia guarda, no passo de conferência de uma importação em partes, o mapeamento, as opções do assistente (JSON do
// módulo) e quantos documentos a planilha tem.
func (Repo) GravarConferencia(ctx context.Context, tx pgx.Tx, id uuid.UUID, mapa map[string]string, opcoes []byte, totalDocumentos int) error {
	b, err := json.Marshal(mapa)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE importacoes SET mapeamento = $2, opcoes = $3, total_documentos = $4 WHERE id = $1`, id, b, opcoes, totalDocumentos)
	return err
}

// Parte é o resultado de uma parte da importação em partes: quantos documentos entraram nela, o cursor, os erros acumulados e se
// foi a última.
type Parte struct {
	Importados      int
	Processadas     int
	TotalDocumentos int
	Erros           []LinhaErro
	Ultima          bool
}

// GravarParte soma os importados da parte, avança o cursor e guarda os erros; na última parte conclui (descarta as linhas da planilha).
func (Repo) GravarParte(ctx context.Context, tx pgx.Tx, id uuid.UUID, p Parte) error {
	if p.Erros == nil {
		p.Erros = []LinhaErro{}
	}
	eb, err := json.Marshal(p.Erros)
	if err != nil {
		return err
	}
	status := StatusImportando
	if p.Ultima {
		status = StatusConcluida
	}
	_, err = tx.Exec(ctx, `UPDATE importacoes SET status = $2, importados = importados + $3, processadas = $4, total_documentos = $5, erros = $6,
		linhas = CASE WHEN $7 THEN '[]'::jsonb ELSE linhas END, concluida_at = CASE WHEN $7 THEN now() END WHERE id = $1`,
		id, status, p.Importados, p.Processadas, p.TotalDocumentos, eb, p.Ultima)
	return err
}

// Encerrar dá por terminada, com erro, uma importação em partes que não pode continuar (os cadastros mudaram entre as partes): sai do
// estado «importando» para a empresa poder enviar outra planilha. O que já foi gravado fica, e as linhas da planilha são descartadas.
func (Repo) Encerrar(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	_, err := tx.Exec(ctx, `UPDATE importacoes SET status = $2, linhas = '[]'::jsonb, concluida_at = now() WHERE id = $1`, id, StatusErro)
	return err
}

// MapeamentoSalvo é o último mapeamento (coluna → campo) que a empresa usou nesta entidade, para sugerir na próxima planilha. Vazio
// (nunca nil) quando não há.
func (Repo) MapeamentoSalvo(ctx context.Context, tx pgx.Tx, entidade string) map[string]string {
	var raw []byte
	m := map[string]string{}
	if err := tx.QueryRow(ctx, `SELECT mapeamento FROM importacao_mapeamentos WHERE entidade = $1`, entidade).Scan(&raw); err == nil {
		db.DecodificarJSONOuVazio(ctx, raw, &m, "importacao_mapeamentos.mapeamento")
	}
	return m
}

// SalvarMapeamento guarda o mapeamento como o último da empresa para a entidade.
func (Repo) SalvarMapeamento(ctx context.Context, tx pgx.Tx, entidade string, mapa map[string]string) error {
	b, err := json.Marshal(mapa)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO importacao_mapeamentos (tenant_id, entidade, mapeamento, updated_by) VALUES (app_tenant(), $1, $2, $3)
		ON CONFLICT (tenant_id, entidade) DO UPDATE SET mapeamento = EXCLUDED.mapeamento, updated_by = EXCLUDED.updated_by, updated_at = now()`,
		entidade, b, authctx.Atual(ctx).AtorID())
	return err
}

// Estados da importação (a coluna `status`, `CHECK … IN (...)` da migration 0590).
const (
	StatusMapeamento = "mapeamento"
	StatusImportando = "importando"
	StatusConcluida  = "concluida"
	StatusErro       = "erro"
)

// Frases de ExigirMapeamento (ROB-81). MsgJaConcluida é a de sempre, para «concluída» e para qualquer estado desconhecido.
const (
	MsgJaConcluida  = "Esta importação já foi concluída."
	MsgEmAndamento  = "Esta importação está em andamento. Aguarde a conclusão."
	MsgTerminouErro = "Esta importação terminou com erro. Envie a planilha novamente."
)

// ExigirMapeamento diz se a importação ainda aceita mapear as colunas ou confirmar: só no estado «mapeamento». Nos outros, devolve o
// 409 com a frase do estado (ROB-81), em vez de chamar de «concluída» uma importação em andamento ou com erro. Os três módulos
// (cadastros, itens, financeiro) chamam isto ao carregar a importação.
func ExigirMapeamento(status string) error {
	switch status {
	case StatusMapeamento:
		return nil
	case StatusImportando:
		return apperr.Conflict(MsgEmAndamento)
	case StatusErro:
		return apperr.Conflict(MsgTerminouErro)
	default: // «concluida» e, por defesa, qualquer valor que a tabela não deveria ter
		return apperr.Conflict(MsgJaConcluida)
	}
}
