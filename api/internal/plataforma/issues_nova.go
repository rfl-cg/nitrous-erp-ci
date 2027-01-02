package plataforma

import (
	"context"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/melhoria"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/texto"
)

var etiquetaDoTipo = map[string]string{"erro": "bug", "funcao": "enhancement", "atualizacao": "dependencies"}

// NovaIssue é a abertura pela tela: confere o dono e o motivo e grava na auditoria junto com o número.
func (s *Service) NovaIssue(ctx context.Context, in IssueNova) (IssueCriada, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return IssueCriada{}, err
	}
	f := apperr.Fields{}
	motivo := exigirMotivo(f, in.Motivo)
	titulo := texto.Espacos(in.Titulo)
	if len([]rune(titulo)) < 3 {
		f.Add("titulo", "Informe um título com pelo menos 3 caracteres.")
	}
	etiqueta, ok := etiquetaDoTipo[in.Tipo]
	if !ok {
		f.Add("tipo", "Selecione o tipo.")
	}
	if in.Pedido == uuid.Nil {
		f.Add("pedido", "Identificação do pedido ausente.")
	}
	if err := f.Err(); err != nil {
		return IssueCriada{}, err
	}
	etiquetas := []string{etiqueta}
	if in.Prioridade != "" {
		etiquetas = append(etiquetas, "prioridade:"+in.Prioridade)
	}
	corpo := strings.TrimSpace(in.Descricao)
	if corpo == "" {
		corpo = "(sem descrição)"
	}
	corpo += "\n\n---\nAberta pela tela «Issues do GitHub» do console do dono."
	numero, err := s.abrirIssue(ctx, pedidoDeIssue{origem: "console", chave: in.Pedido.String(), titulo: titulo, corpo: corpo, etiquetas: etiquetas,
		aoSalvar: func(tx pgx.Tx, n int) error {
			return s.auditarTx(ctx, tx, d, Acao{Nome: "issue.abrir", AlvoTipo: "issue", AlvoNome: "nº " + strconv.Itoa(n), Motivo: motivo,
				Dados: map[string]any{"numero": n, "titulo": melhoria.Sanitizar(titulo), "etiquetas": etiquetas}})
		}})
	if err != nil {
		return IssueCriada{}, err
	}
	return IssueCriada{Numero: numero, URL: s.urlDaIssue(numero)}, nil
}

// urlDaIssue é o endereço da issue no GitHub; vazio quando o repositório não está definido.
func (s *Service) urlDaIssue(numero int) string {
	repo := s.gh.console.Repo()
	if repo == "" {
		return ""
	}
	return linkRepo(repo, "/issues/"+strconv.Itoa(numero))
}
