// Package buscaglobal é a busca geral do sistema (motor-63): um pedido só, com grupos de até cinco achados.
//
// Não tem consulta própria: cada grupo é a lista que o módulo já tem, chamada com o texto digitado. Assim valem as mesmas regras de
// permissão, loja, alcance de registro e campos escondidos da tela. Grupo que a pessoa não pode ver nem aparece; grupo que falha ou
// passa do tempo vai para `incompletos` sem derrubar os outros.
package buscaglobal

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/estoque"
	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/fiscal/notasservico"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/vendas"
)

const (
	porGrupo = 5
	// MaxConsulta corta o texto digitado (o HTTP recusa acima disso; o MCP só corta).
	MaxConsulta = 200
	// daLista é quantas linhas a lista de documentos devolve antes de a relevância escolher as cinco (ela vem por data).
	daLista = 20

	// simultaneos é o mínimo de grupos que rodam ao mesmo tempo somando TODOS os pedidos: cada um ocupa uma conexão, e o pool da
	// aplicação pode ter só 4 (padrão do pgx numa máquina pequena). A busca, chamada enquanto se digita, não pode travar as outras
	// telas; num pool maior ela fica com um quarto dele (New).
	simultaneos = 2
	prazoGrupo  = 3 * time.Second // a lista de produtos com 50 mil itens leva mais de 2 s numa busca com erro de digitação
	prazoTotal  = 5 * time.Second
)

var errPanico = errors.New("falha inesperada na busca")

// Os tipos de grupo, na ordem em que aparecem.
const (
	GrupoClientes      = "clientes"
	GrupoFornecedores  = "fornecedores"
	GrupoProdutos      = "produtos"
	GrupoServicos      = "servicos"
	GrupoVendas        = "vendas"
	GrupoOrcamentos    = "orcamentos"
	GrupoCompras       = "compras"
	GrupoReceber       = "contas_receber"
	GrupoPagar         = "contas_pagar"
	GrupoNotas         = "notas_fiscais"
	GrupoNotasServico  = "notas_servico"
	GrupoFuncionarios  = "funcionarios"
	subtipoProduto     = "produto"
	subtipoServico     = "servico"
	subtipoNFe         = "nfe"
	subtipoNFCe        = "nfce"
	tamanhoMaxDoNumero = 12
)

// ResultadoBuscaGlobal é a resposta da busca geral.
type ResultadoBuscaGlobal struct {
	Q           string             `json:"q"`
	Grupos      []GrupoBuscaGlobal `json:"grupos" doc:"Somente os grupos com resultados e que o usuário pode ver"`
	Incompletos []string           `json:"incompletos" doc:"Grupos que falharam ou passaram do tempo: vale tentar novamente"`
}

// GrupoBuscaGlobal é um tipo de registro, com até cinco achados, o mais parecido primeiro.
type GrupoBuscaGlobal struct {
	Tipo  string              `json:"tipo" enum:"clientes,fornecedores,produtos,servicos,vendas,orcamentos,compras,contas_receber,contas_pagar,notas_fiscais,notas_servico,funcionarios"`
	Itens []AchadoBuscaGlobal `json:"itens"`
}

// AchadoBuscaGlobal é um registro achado, com o bastante para mostrar a linha e abrir o registro.
type AchadoBuscaGlobal struct {
	ID         uuid.UUID `json:"id"`
	Subtipo    string    `json:"subtipo,omitempty" required:"false" doc:"Compras: produto ou servico. Notas fiscais: nfe ou nfce"`
	Titulo     string    `json:"titulo"`
	Codigo     string    `json:"codigo" doc:"Código do cadastro ou número do documento"`
	Detalhe    string    `json:"detalhe,omitempty" required:"false"`
	Documento  string    `json:"documento,omitempty" required:"false" doc:"CPF/CNPJ de cliente ou fornecedor" sensivel:"pessoal"`
	Valor      string    `json:"valor,omitempty" required:"false"`
	ValorCusto string    `json:"valor_custo,omitempty" required:"false" doc:"Total da compra" sensivel:"custo"`
	Data       string    `json:"data,omitempty" required:"false" doc:"AAAA-MM-DD"`
	Inativo    bool      `json:"inativo,omitempty" required:"false" doc:"Cadastro inativo (cliente, fornecedor, produto, serviço ou funcionário)"`
	// FotoID é a foto principal de produto ou serviço (GET /campo/foto/{id}), para a linha de produto da busca (sugestoes-63).
	FotoID *uuid.UUID `json:"foto_id,omitempty" required:"false" doc:"Foto principal do produto ou serviço (GET /campo/foto/{id})"`
}

// Service junta as listas dos módulos.
type Service struct {
	cadastros  *cadastros.Service
	itens      *itens.Service
	vendas     *vendas.Service
	estoque    *estoque.Service
	financeiro *financeiro.Service
	notas      *notas.Service
	nfse       *notasservico.Service
	vagas      chan struct{} // as vagas de todos os pedidos; quem espera não segura conexão
}

// New monta a busca geral sobre os services dos módulos. `pool` é o máximo de conexões da aplicação (0 quando não há banco): a busca
// usa um quarto dele, e nunca menos que `simultaneos`.
func New(c *cadastros.Service, i *itens.Service, v *vendas.Service, e *estoque.Service, f *financeiro.Service, n *notas.Service, s *notasservico.Service, pool int32) *Service {
	return &Service{cadastros: c, itens: i, vendas: v, estoque: e, financeiro: f, notas: n, nfse: s, vagas: make(chan struct{}, max(simultaneos, int(pool)/4))}
}

// consulta é o texto já limpo; numero > 0 quando ele é só um número (de documento).
type consulta struct {
	q      string
	numero int64
}

type grupo struct {
	tipo, perm string
	modulo     acesso.ModuloIA // para o perfil de IA (MCP)
	buscar     func(*Service, context.Context, consulta) ([]AchadoBuscaGlobal, error)
}

var grupos = []grupo{
	{GrupoClientes, "cadastros.clientes.ver", acesso.IACadastros, pessoas(cadastros.Cliente)},
	{GrupoFornecedores, "cadastros.fornecedores.ver", acesso.IACadastros, pessoas(cadastros.Fornecedor)},
	{GrupoProdutos, "itens.produtos.ver", acesso.IAItens, produtos(itens.Produto)},
	{GrupoServicos, "itens.servicos.ver", acesso.IAItens, produtos(itens.Servico)},
	{GrupoVendas, "vendas.vendas.ver", acesso.IAVendas, pedidos(vendas.Venda)},
	{GrupoOrcamentos, "vendas.orcamentos.ver", acesso.IAVendas, pedidos(vendas.Orcamento)},
	{GrupoCompras, "estoque.compras.ver", acesso.IAEstoque, (*Service).compras},
	{GrupoReceber, "financeiro.receber.ver", acesso.IAFinanceiro, contas(financeiro.Receber)},
	{GrupoPagar, "financeiro.pagar.ver", acesso.IAFinanceiro, contas(financeiro.Pagar)},
	{GrupoNotas, "fiscal.notas.ver", acesso.IAFiscal, (*Service).notasFiscais},
	{GrupoNotasServico, "fiscal.nfse.ver", acesso.IAFiscal, (*Service).notasDeServico},
	{GrupoFuncionarios, "cadastros.funcionarios.ver", acesso.IACadastros, (*Service).funcionarios},
}

// Permissoes é a alternativa («a|b|c») das permissões de ver dos grupos: quem tem alguma usa a busca.
func Permissoes() string {
	ps := make([]string, len(grupos))
	for i, g := range grupos {
		ps[i] = g.perm
	}
	return strings.Join(ps, "|")
}

// Buscar procura q em todos os grupos que a pessoa pode ver. permite (pode ser nil) restringe os módulos, como o perfil de IA no MCP.
func (s *Service) Buscar(ctx context.Context, q string, permite func(acesso.ModuloIA) bool) (ResultadoBuscaGlobal, error) {
	q = strings.TrimSpace(q)
	if utf8.RuneCountInString(q) > MaxConsulta {
		q = strings.TrimSpace(string([]rune(q)[:MaxConsulta]))
	}
	out := ResultadoBuscaGlobal{Q: q, Grupos: []GrupoBuscaGlobal{}, Incompletos: []string{}}
	if err := perms.Require(ctx, Permissoes()); err != nil { // sem nenhum dos grupos, 403; a rota declara a mesma expressão
		return out, err
	}
	var podem []grupo
	for _, g := range grupos {
		if perms.Has(ctx, g.perm) && (permite == nil || permite(g.modulo)) {
			podem = append(podem, g)
		}
	}
	if q == "" {
		return out, nil
	}
	c := consulta{q: q, numero: numeroDe(q)}

	total, fim := context.WithTimeout(ctx, prazoTotal)
	defer fim()
	achados := make([][]AchadoBuscaGlobal, len(podem))
	erros := make([]error, len(podem))
	var espera sync.WaitGroup
	for i, g := range podem {
		espera.Add(1)
		erros[i] = errPanico // fica se o grupo estourar: jobs.Go contém e registra o pânico, sem derrubar os outros
		jobs.Go(ctx, "busca geral: "+g.tipo, func() {
			defer espera.Done()
			select {
			case s.vagas <- struct{}{}:
				defer func() { <-s.vagas }()
			case <-total.Done():
				erros[i] = total.Err()
				return
			}
			dele, fimDele := context.WithTimeout(total, prazoGrupo)
			defer fimDele()
			achados[i], erros[i] = g.buscar(s, dele, c)
		})
	}
	espera.Wait()
	if err := ctx.Err(); err != nil {
		return out, err
	}
	for i, g := range podem {
		switch err := erros[i]; {
		case err != nil && proibido(err): // o módulo recusou: o grupo não existe para esta pessoa
		case err != nil:
			if !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, errPanico) { // o pânico já foi registrado
				observ.Falha(ctx, "busca geral: "+g.tipo, err)
			}
			slog.WarnContext(ctx, "busca geral: grupo sem resposta", "grupo", g.tipo, "err", err)
			out.Incompletos = append(out.Incompletos, g.tipo)
		case len(achados[i]) > 0:
			out.Grupos = append(out.Grupos, GrupoBuscaGlobal{Tipo: g.tipo, Itens: achados[i]})
		}
	}
	return out, nil
}

func proibido(err error) bool {
	var e *apperr.Error
	return errors.As(err, &e) && e.Kind == apperr.KindForbidden
}

// numeroDe devolve o número de documento digitado («123» ou «#123»), ou 0.
func numeroDe(q string) int64 {
	d := strings.TrimPrefix(q, "#")
	if len(d) > tamanhoMaxDoNumero || !br.SoDigitos(d) {
		return 0
	}
	n, err := strconv.ParseInt(d, 10, 64)
	if err != nil {
		return 0
	}
	return n
}
