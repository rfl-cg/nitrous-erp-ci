package itens

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/perms"
)

type FiltrosItem struct {
	httpapi.ListParams
	Ativo            string `query:"ativo" doc:"true ou false"`
	GrupoID          string `query:"grupo_id" doc:"id (uuid) do grupo ou «sem» para produtos sem grupo"`
	LojaID           string `query:"loja_id" doc:"Exibe apenas itens desta loja e o estoque dela"`
	FornecedorID     string `query:"fornecedor_id"`
	TagID            string `query:"tag_id" doc:"Apenas os produtos com esta tag"`
	SituacaoEstoque  string `query:"situacao_estoque" enum:"abaixo_minimo,zerado,negativo,acima_maximo,com_estoque,sem_estoque,minimo_alcancado,maximo_alcancado," doc:"Filtro rápido de estoque"`
	CampoExtraID     string `query:"campo_extra_id" doc:"Filtra pelo valor de um campo extra (ex.: Marca)"`
	CampoExtraValor  string `query:"campo_extra_valor"`
	CamposExtras     string `query:"campos_extras" maxLength:"4000" doc:"Vários campos extras de uma vez (todos precisam corresponder): objeto JSON {id do campo: trecho do valor}"`
	Localizacao      string `query:"localizacao" maxLength:"60" doc:"Trecho da localização no estoque"`
	ValorDe          string `query:"valor_de" maxLength:"20" doc:"Apenas serviços: valor de venda a partir de (ex.: 10,00)"`
	ValorAte         string `query:"valor_ate" maxLength:"20" doc:"Apenas serviços: valor de venda até"`
	IDs              string `query:"ids" doc:"Apenas estes itens (ids separados por vírgula)"`
	ComVariacoes     bool   `query:"com_variacoes" doc:"Quando true, inclui as variações de cada produto com variações (preço, estoque, mínimo e foto)"`
	IncluirSubgrupos bool   `query:"incluir_subgrupos" doc:"Com grupo_id: inclui os produtos dos subgrupos em todos os níveis (sem ele, só o grupo e os subgrupos diretos)"`
}

func (f FiltrosItem) filtro() Filtro {
	return Filtro{Q: f.Q, Page: f.Page, PerPage: f.PerPage, Sort: f.Sort, Order: f.Order, Ativo: f.Ativo, GrupoID: f.GrupoID, LojaID: f.LojaID,
		FornecedorID: f.FornecedorID, TagID: f.TagID, SituacaoEstoque: f.SituacaoEstoque, CampoExtraID: f.CampoExtraID, CampoExtraValor: f.CampoExtraValor,
		CamposExtras: f.CamposExtras, Localizacao: f.Localizacao, ValorDe: f.ValorDe, ValorAte: f.ValorAte, ComVariacoes: f.ComVariacoes,
		IncluirSubgrupos: f.IncluirSubgrupos}.comIDs(f.IDs)
}

func arquivo(b []byte, nome, tipo string) *httpapi.FileOutput {
	return &httpapi.FileOutput{ContentType: tipo, ContentDisposition: httpapi.Disposicao("attachment", nome), Body: b}
}

const xlsxMime = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"

type afetadosOut struct {
	Body struct {
		Afetados int `json:"afetados"`
	}
}

func afetados(n int) *afetadosOut {
	o := &afetadosOut{}
	o.Body.Afetados = n
	return o
}

func (s *Service) Register(api huma.API) {
	sec := httpapi.Bearer
	s.registrarReajuste(api)
	s.registrarTags(api)
	huma.Register(api, huma.Operation{OperationID: "listar-produtos-para-compra", Method: http.MethodGet,
		Path: "/produtos/para-compra", Summary: "Listar produtos para preencher compra", Tags: []string{"Compras de produtos"}, Security: sec},
		func(ctx context.Context, in *FiltrosItem) (*httpapi.PageOutput[ItemResumo], error) {
			if in.PerPage <= 0 {
				in.PerPage = s.db.PaginaPadrao(ctx)
			}
			l, total, err := s.ListarProdutosParaCompra(ctx, in.filtro())
			return &httpapi.PageOutput[ItemResumo]{Body: httpapi.Page[ItemResumo]{Items: l, Total: total, Page: in.Page, PerPage: in.PerPage}}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "cadastrar-produto-da-nfe", Method: http.MethodPost, DefaultStatus: 201,
		Path: "/produtos/da-nfe", Summary: "Cadastrar produto novo a partir de um item da NF-e do fornecedor (YT-01)", Tags: []string{"Compras de produtos"}, Security: sec},
		func(ctx context.Context, in *struct{ Body ItemNFeInput }) (*struct{ Body Item }, error) {
			it, err := s.CadastrarDaNFe(ctx, in.Body)
			return &struct{ Body Item }{it}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "servico-uso-consumo", Method: http.MethodPost,
		Path: "/servicos/uso-consumo", Summary: "Serviço genérico «Uso e consumo» para itens da NF-e ignorados (cria na primeira vez) (YT-01)", Tags: []string{"Compras de produtos"}, Security: sec},
		func(ctx context.Context, in *struct{}) (*struct{ Body Item }, error) {
			it, err := s.ServicoUsoConsumo(ctx)
			return &struct{ Body Item }{it}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "servico-ativo-imobilizado", Method: http.MethodPost,
		Path: "/servicos/ativo-imobilizado", Summary: "Serviço genérico «Ativo imobilizado» para linhas de compra de bem do ativo (cria na primeira vez) (CT-10)", Tags: []string{"Compras de produtos"}, Security: sec},
		func(ctx context.Context, in *struct{}) (*struct{ Body Item }, error) {
			it, err := s.ServicoAtivoImobilizado(ctx)
			return &struct{ Body Item }{it}, httpapi.Err(ctx, err)
		})
	for _, tipo := range []Tipo{Produto, Servico} {
		tipo := tipo
		plural := map[Tipo]string{Produto: "produtos", Servico: "servicos"}[tipo]
		base := "/" + plural
		tag := []string{"Itens: " + map[Tipo]string{Produto: "Produtos", Servico: "Serviços"}[tipo]}
		op := func(id, method, path, summary string) huma.Operation {
			return huma.Operation{OperationID: id + "-" + plural, Method: method, Path: path, Summary: summary, Tags: tag, Security: sec}
		}
		huma.Register(api, op("listar", http.MethodGet, base, "Listar "+plural),
			func(ctx context.Context, in *FiltrosItem) (*httpapi.PageOutput[ItemResumo], error) {
				if in.PerPage <= 0 {
					in.PerPage = s.db.PaginaPadrao(ctx)
				}
				l, total, err := s.Listar(ctx, tipo, in.filtro())
				return &httpapi.PageOutput[ItemResumo]{Body: httpapi.Page[ItemResumo]{Items: l, Total: total, Page: in.Page, PerPage: in.PerPage}}, httpapi.Err(ctx, err)
			})
		huma.Register(api, op("resumo", http.MethodGet, base+"/resumo", "Totais por situação de estoque"),
			func(ctx context.Context, in *struct {
				LojaID string `query:"loja_id"`
			}) (*struct{ Body ResumoEstoque }, error) {
				r, err := s.Resumo(ctx, tipo, in.LojaID)
				return &struct{ Body ResumoEstoque }{r}, httpapi.Err(ctx, err)
			})
		o := op("criar", http.MethodPost, base, "Criar "+tipo.nomeMin())
		o.DefaultStatus = 201
		huma.Register(api, idempotencia.Marcar(o), func(ctx context.Context, in *struct{ Body ItemInput }) (*struct{ Body Item }, error) {
			it, err := s.Criar(ctx, tipo, in.Body)
			return &struct{ Body Item }{it}, httpapi.Err(ctx, err)
		})
		huma.Register(api, op("obter", http.MethodGet, base+"/{id}", "Ver "+tipo.nomeMin()),
			func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body Item }, error) {
				it, err := s.Obter(ctx, tipo, uuid.MustParse(in.ID))
				return &struct{ Body Item }{it}, httpapi.Err(ctx, err)
			})
		huma.Register(api, op("obter-para-operacao-estoque", http.MethodGet, base+"/{id}/para-operacao-estoque", "Obter dados para preencher operação de estoque"),
			func(ctx context.Context, in *struct {
				httpapi.IDPath
				Operacao string `query:"operacao" enum:"compra,ajuste,transferencia" required:"true"`
			}) (*struct{ Body ItemOperacao }, error) {
				it, err := s.ObterParaOperacao(ctx, tipo, uuid.MustParse(in.ID), in.Operacao)
				return &struct{ Body ItemOperacao }{it}, httpapi.Err(ctx, err)
			})
		huma.Register(api, op("atualizar", http.MethodPut, base+"/{id}", "Atualizar "+tipo.nomeMin()+" (substitui todos os dados)"),
			func(ctx context.Context, in *struct {
				httpapi.IDPath
				Body ItemEdicao
			}) (*struct{ Body Item }, error) {
				it, err := s.Atualizar(ctx, tipo, uuid.MustParse(in.ID), in.Body)
				return &struct{ Body Item }{it}, httpapi.Err(ctx, err)
			})
		o = op("excluir", http.MethodDelete, base+"/{id}", "Excluir "+tipo.nomeMin())
		o.DefaultStatus = 204
		huma.Register(api, o, func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.Excluir(ctx, tipo, uuid.MustParse(in.ID)))
		})
		huma.Register(api, op("acoes-em-massa", http.MethodPost, base+"/acoes-em-massa", "Ativar, inativar, excluir, alterar grupo ou ajustar vários"),
			func(ctx context.Context, in *struct{ Body AcaoEmMassaItens }) (*afetadosOut, error) {
				n, err := s.EmMassa(ctx, tipo, in.Body)
				return afetados(n), httpapi.Err(ctx, err)
			})
		huma.Register(api, op("eventos", http.MethodGet, base+"/{id}/eventos", "Histórico de alterações"),
			func(ctx context.Context, in *httpapi.IDPath) (*httpapi.ListaOut[[]audit.Evento], error) {
				return httpapi.ComTeto(ctx, func(ctx context.Context) ([]audit.Evento, error) { return s.Eventos(ctx, tipo, uuid.MustParse(in.ID)) })
			})
		huma.Register(api, op("historico-valores", http.MethodGet, base+"/{id}/historico-valores", "Histórico de preços por tabela e de custo (IT-01)"),
			func(ctx context.Context, in *struct {
				httpapi.IDPath
				FiltroHistoricoValores
			}) (*struct{ Body HistoricoValores }, error) {
				h, err := s.HistoricoValores(ctx, tipo, uuid.MustParse(in.ID), in.FiltroHistoricoValores)
				return &struct{ Body HistoricoValores }{h}, httpapi.Err(ctx, err)
			})
		huma.Register(api, op("pedir-exportacao", http.MethodPost, base+"/exportar/aprovacao", "Solicitar autorização para exportar a lista"),
			func(ctx context.Context, in *struct {
				FiltrosItem
				Body struct {
					Motivo string `json:"motivo" minLength:"1" maxLength:"300"`
				}
			}) (*struct{}, error) {
				_, _, err := s.Exportar(ctx, tipo, in.filtro(), "xlsx", aprovacao.PedidoSaida{Motivo: in.Body.Motivo, Pedir: true})
				return nil, httpapi.Err(ctx, err)
			})
		huma.Register(api, op("exportar", http.MethodGet, base+"/exportar", "Exportar lista (xlsx ou csv)"),
			func(ctx context.Context, in *struct {
				FiltrosItem
				Formato string `query:"formato" enum:"xlsx,csv" default:"xlsx"`
				Motivo  string `header:"X-Motivo-Exportacao" maxLength:"3605"`
			}) (*httpapi.FileOutput, error) {
				b, nome, err := s.Exportar(ctx, tipo, in.filtro(), in.Formato, aprovacao.PedidoSaida{Motivo: in.Motivo})
				if err != nil {
					return nil, httpapi.Err(ctx, err)
				}
				mime := xlsxMime
				if in.Formato == "csv" {
					mime = "text/csv; charset=utf-8"
				}
				return arquivo(b, nome, mime), nil
			})
		o = op("enviar-foto", http.MethodPost, base+"/{id}/fotos", "Enviar foto (até 10 por item, 5 MB cada)")
		o.DefaultStatus = 201
		huma.Register(api, o, func(ctx context.Context, in *struct {
			httpapi.IDPath
			cadastros.UploadIn
			httpapi.VersaoQuery
		}) (*struct{ Body FotoEnviada }, error) {
			arq := in.RawBody.Data().Arquivo
			b, err := httpapi.LerUpload(arq, maxFoto)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			f, err := s.EnviarFoto(ctx, tipo, uuid.MustParse(in.ID), arq.Filename, b, in.VersaoEsperada())
			return &struct{ Body FotoEnviada }{f}, httpapi.Err(ctx, err)
		})
		type ordemFotosOut struct {
			httpapi.VersaoHeader
			Body []Foto
		}
		huma.Register(api, op("ordenar-fotos", http.MethodPut, base+"/{id}/fotos/ordem", "Reordenar fotos (a primeira é a principal)"),
			func(ctx context.Context, in *struct {
				httpapi.IDPath
				Body struct {
					edicao.Precondicao
					IDs []uuid.UUID `json:"ids" maxItems:"1000"`
				}
			}) (*ordemFotosOut, error) {
				f, atual, err := s.OrdenarFotos(ctx, tipo, uuid.MustParse(in.ID), in.Body.IDs, in.Body.Versao)
				return &ordemFotosOut{VersaoHeader: httpapi.HeaderVersao(atual), Body: f}, httpapi.Err(ctx, err)
			})
		// importação
		huma.Register(api, op("modelo-importacao", http.MethodGet, base+"/importacoes/modelo", "Baixar planilha modelo"),
			func(ctx context.Context, _ *httpapi.Empty) (*httpapi.FileOutput, error) {
				b, nome, err := s.ModeloPlanilha(tipo)
				if err != nil {
					return nil, httpapi.Err(ctx, err)
				}
				return arquivo(b, nome, xlsxMime), nil
			})
		o = op("iniciar-importacao", http.MethodPost, base+"/importacoes", "Enviar planilha (passo 1)")
		o.DefaultStatus = 201
		huma.Register(api, o, func(ctx context.Context, in *cadastros.UploadIn) (*struct{ Body cadastros.Importacao }, error) {
			arq := in.RawBody.Data().Arquivo
			b, err := httpapi.LerUpload(arq, cadastros.MaxImportacao)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			imp, err := s.IniciarImportacao(ctx, tipo, arq.Filename, b)
			return &struct{ Body cadastros.Importacao }{imp}, httpapi.Err(ctx, err)
		})
		huma.Register(api, op("historico-importacoes", http.MethodGet, base+"/importacoes", "Histórico de importações"),
			func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []cadastros.Importacao }, error) {
				l, err := s.HistoricoImportacoes(ctx, tipo)
				return &struct{ Body []cadastros.Importacao }{l}, httpapi.Err(ctx, err)
			})
	}

	itag := []string{"Itens: importação"}
	huma.Register(api, huma.Operation{OperationID: "obter-importacao-itens", Method: http.MethodGet, Path: "/importacoes-itens/{id}", Summary: "Ver importação de itens", Tags: itag, Security: sec},
		func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body cadastros.Importacao }, error) {
			imp, err := s.ObterImportacao(ctx, uuid.MustParse(in.ID))
			return &struct{ Body cadastros.Importacao }{imp}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "mapear-importacao-itens", Method: http.MethodPut, Path: "/importacoes-itens/{id}/mapeamento", Summary: "Vincular colunas aos campos e conferir (passos 2 e 3)", Tags: itag, Security: sec},
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body struct {
				Mapeamento map[string]string `json:"mapeamento"`
			}
		}) (*struct{ Body PreviaItens }, error) {
			p, err := s.MapearImportacao(ctx, uuid.MustParse(in.ID), in.Body.Mapeamento)
			return &struct{ Body PreviaItens }{p}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "confirmar-importacao-itens", Method: http.MethodPost, Path: "/importacoes-itens/{id}/confirmar", Summary: "Importar as linhas válidas (passo 4)", Tags: itag, Security: sec},
		func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body cadastros.Importacao }, error) {
			imp, err := s.ConfirmarImportacao(ctx, uuid.MustParse(in.ID))
			return &struct{ Body cadastros.Importacao }{imp}, httpapi.Err(ctx, err)
		})

	ptag := []string{"Itens: Produtos"}
	huma.Register(api, huma.Operation{OperationID: "gerar-codigo-item", Method: http.MethodPost, Path: "/itens/gerar-codigo", Summary: "Gerar código interno ou de barras (EAN-13 de uso interno)", Tags: ptag, Security: sec},
		func(ctx context.Context, in *struct {
			Tipo string `query:"tipo" enum:"interno,barras" default:"interno"`
		}) (*struct {
			Body struct {
				Codigo string `json:"codigo"`
			}
		}, error) {
			c, err := s.GerarCodigo(ctx, in.Tipo)
			out := &struct {
				Body struct {
					Codigo string `json:"codigo"`
				}
			}{}
			out.Body.Codigo = c
			return out, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "sugerir-itens", Method: http.MethodGet, Path: "/itens/sugestoes", Summary: "Buscar produtos (com variações) e serviços pelo nome, código ou código de barras", Tags: ptag, Security: sec},
		func(ctx context.Context, in *struct {
			Q      string `query:"q"`
			Limite int    `query:"limite" default:"15" minimum:"1" maximum:"50"`
			Modo   string `query:"modo" enum:"qualquer,todas" default:"qualquer" doc:"qualquer: basta uma palavra; todas: exige todas as palavras, em qualquer ordem"`
			Uso    string `query:"uso" enum:"compra,venda," doc:"OE-10: contexto de uso da busca. O código de uma embalagem de outro uso localiza o produto, mas sem a embalagem (a caixa exclusiva de compra não é aceita em uma venda)"`
			IDs    string `query:"ids" maxLength:"4000" doc:"Confere só estes itens (ids separados por vírgula, até 50), com as mesmas condições e permissões da busca; o limite não se aplica"`
		}) (*struct{ Body []Sugestao }, error) {
			l, err := s.Sugerir(ctx, in.Q, in.Limite, in.Modo, in.Uso, in.IDs)
			return &struct{ Body []Sugestao }{l}, httpapi.Err(ctx, err)
		})
	// OE-10: embalagens e códigos de barras adicionais
	type embPath struct {
		ID    string `path:"id" format:"uuid"`
		EmbID string `path:"emb_id" format:"uuid"`
		httpapi.VersaoQuery
	}
	huma.Register(api, huma.Operation{OperationID: "listar-embalagens-produto", Method: http.MethodGet, Path: "/produtos/{id}/embalagens", Summary: "Embalagens e códigos de barras do produto (OE-10)", Tags: ptag, Security: sec},
		func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body EmbalagensItem }, error) {
			r, err := s.EmbalagensDoItem(ctx, uuid.MustParse(in.ID))
			return &struct{ Body EmbalagensItem }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "criar-embalagem-produto", Method: http.MethodPost, Path: "/produtos/{id}/embalagens", Summary: "Acrescentar uma embalagem ao produto (OE-10)", Tags: ptag, Security: sec, DefaultStatus: 201},
		func(ctx context.Context, in *struct {
			ID   string `path:"id" format:"uuid"`
			Body EmbalagemInput
		}) (*struct{ Body EmbalagensItem }, error) {
			r, err := s.CriarEmbalagem(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body EmbalagensItem }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "atualizar-embalagem-produto", Method: http.MethodPut, Path: "/produtos/{id}/embalagens/{emb_id}", Summary: "Editar uma embalagem do produto (OE-10)", Tags: ptag, Security: sec},
		func(ctx context.Context, in *struct {
			ID    string `path:"id" format:"uuid"`
			EmbID string `path:"emb_id" format:"uuid"`
			Body  EmbalagemInput
		}) (*struct{ Body EmbalagensItem }, error) {
			r, err := s.AtualizarEmbalagem(ctx, uuid.MustParse(in.ID), uuid.MustParse(in.EmbID), in.Body)
			return &struct{ Body EmbalagensItem }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "excluir-embalagem-produto", Method: http.MethodDelete, Path: "/produtos/{id}/embalagens/{emb_id}", Summary: "Remover uma embalagem do produto (OE-10)", Tags: ptag, Security: sec},
		func(ctx context.Context, in *embPath) (*struct{ Body EmbalagensItem }, error) {
			r, err := s.ExcluirEmbalagem(ctx, uuid.MustParse(in.ID), uuid.MustParse(in.EmbID), in.VersaoEsperada())
			return &struct{ Body EmbalagensItem }{r}, httpapi.Err(ctx, err)
		})
	// ALT-01: item alternativo (substituto sugerido)
	type altPath struct {
		ID    string `path:"id" format:"uuid"`
		AltID string `path:"alt_id" format:"uuid"`
	}
	huma.Register(api, huma.Operation{OperationID: "listar-alternativos-produto", Method: http.MethodGet, Path: "/produtos/{id}/alternativos", Summary: "Itens alternativos (substitutos) do produto (ALT-01)", Tags: ptag, Security: sec},
		func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body AlternativosItem }, error) {
			r, err := s.AlternativosDoItem(ctx, uuid.MustParse(in.ID))
			return &struct{ Body AlternativosItem }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "criar-alternativo-produto", Method: http.MethodPost, Path: "/produtos/{id}/alternativos", Summary: "Vincular um item alternativo ao produto (ALT-01)", Tags: ptag, Security: sec, DefaultStatus: 201},
		func(ctx context.Context, in *struct {
			ID   string `path:"id" format:"uuid"`
			Body AlternativoInput
		}) (*struct{ Body AlternativosItem }, error) {
			r, err := s.SalvarAlternativo(ctx, uuid.MustParse(in.ID), uuid.Nil, in.Body)
			return &struct{ Body AlternativosItem }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "atualizar-alternativo-produto", Method: http.MethodPut, Path: "/produtos/{id}/alternativos/{alt_id}", Summary: "Editar o vínculo de um alternativo (ALT-01)", Tags: ptag, Security: sec},
		func(ctx context.Context, in *struct {
			ID    string `path:"id" format:"uuid"`
			AltID string `path:"alt_id" format:"uuid"`
			Body  AlternativoInput
		}) (*struct{ Body AlternativosItem }, error) {
			r, err := s.SalvarAlternativo(ctx, uuid.MustParse(in.ID), uuid.MustParse(in.AltID), in.Body)
			return &struct{ Body AlternativosItem }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "excluir-alternativo-produto", Method: http.MethodDelete, Path: "/produtos/{id}/alternativos/{alt_id}", Summary: "Desfazer o vínculo de um alternativo (ALT-01)", Tags: ptag, Security: sec},
		func(ctx context.Context, in *altPath) (*struct{ Body AlternativosItem }, error) {
			r, err := s.ExcluirAlternativo(ctx, uuid.MustParse(in.ID), uuid.MustParse(in.AltID))
			return &struct{ Body AlternativosItem }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "alternativas-com-saldo-produto", Method: http.MethodGet, Path: "/produtos/{id}/alternativas-com-saldo", Summary: "Alternativos do produto com saldo na loja, para a venda oferecer o substituto (ALT-01)", Tags: ptag, Security: sec},
		func(ctx context.Context, in *struct {
			ID         string `path:"id" format:"uuid"`
			LojaID     string `query:"loja_id" required:"false" doc:"Vazio: a loja ativa"`
			Quantidade string `query:"quantidade" required:"false" doc:"Quantidade pedida em unidades base (padrão 1)"`
		}) (*struct{ Body AlternativasComSaldo }, error) {
			loja, err := perms.ParseLojaFiltro(in.LojaID)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			r, err := s.AlternativasComSaldoDoItem(ctx, uuid.MustParse(in.ID), loja, in.Quantidade)
			return &struct{ Body AlternativasComSaldo }{r}, httpapi.Err(ctx, err)
		})
	// FOR-01: preço do fornecedor com vigência, desconto e histórico
	huma.Register(api, huma.Operation{OperationID: "listar-precos-fornecedor-produto", Method: http.MethodGet, Path: "/produtos/{id}/precos-fornecedor", Summary: "Preços dos fornecedores do produto, vigência, melhor preço e histórico (FOR-01)", Tags: ptag, Security: sec},
		func(ctx context.Context, in *struct {
			ID         string `path:"id" format:"uuid"`
			Quantidade string `query:"quantidade" doc:"Quantidade para escolher o melhor preço (padrão 1)"`
		}) (*struct{ Body PrecosFornecedorItem }, error) {
			r, err := s.PrecosFornecedorDoItem(ctx, uuid.MustParse(in.ID), in.Quantidade)
			return &struct{ Body PrecosFornecedorItem }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "definir-preco-fornecedor-produto", Method: http.MethodPut, Path: "/produtos/{id}/precos-fornecedor/{fornecedor_id}", Summary: "Definir preço, desconto e vigência do produto num fornecedor (FOR-01)", Tags: ptag, Security: sec},
		func(ctx context.Context, in *struct {
			ID           string `path:"id" format:"uuid"`
			FornecedorID string `path:"fornecedor_id" format:"uuid"`
			Body         PrecoFornecedorInput
		}) (*struct{ Body PrecosFornecedorItem }, error) {
			r, err := s.DefinirPrecoFornecedor(ctx, uuid.MustParse(in.ID), uuid.MustParse(in.FornecedorID), in.Body)
			return &struct{ Body PrecosFornecedorItem }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "buscar-item-por-codigo", Method: http.MethodGet, Path: "/itens/por-codigo", Summary: "Localizar o produto de um código de barras, de embalagem ou interno (OE-10)", Tags: ptag, Security: sec},
		func(ctx context.Context, in *struct {
			Codigo string `query:"codigo" minLength:"1" maxLength:"60"`
			Uso    string `query:"uso" enum:"compra,venda," doc:"Onde o código foi lido. O código de uma embalagem de outro uso volta como produto (via embalagem_outro_uso), sem a embalagem"`
		}) (*struct{ Body []CodigoResolvido }, error) {
			r, err := s.ResolverCodigo(ctx, in.Codigo, in.Uso)
			return &struct{ Body []CodigoResolvido }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "ajustar-precos", Method: http.MethodPost, Path: "/tabelas-preco/ajustar", Summary: "Ajustar valores de venda em massa", Tags: ptag, Security: sec},
		func(ctx context.Context, in *struct{ Body AjustePrecos }) (*afetadosOut, error) {
			n, err := s.AjustarPrecos(ctx, in.Body)
			return afetados(n), httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "itens-para-etiqueta", Method: http.MethodGet, Path: "/etiquetas/itens", Summary: "Produtos para gerar etiquetas (variações separadas)", Tags: ptag, Security: sec},
		func(ctx context.Context, in *struct {
			FiltrosItem
			TabelaID string `query:"tabela_id" doc:"Tabela do valor impresso (vazio: padrão)"`
		}) (*httpapi.PageOutput[EtiquetaItem], error) {
			if in.PerPage <= 0 {
				in.PerPage = s.db.PaginaPadrao(ctx)
			}
			l, total, err := s.ItensParaEtiqueta(ctx, in.filtro(), in.TabelaID)
			return &httpapi.PageOutput[EtiquetaItem]{Body: httpapi.Page[EtiquetaItem]{Items: l, Total: total, Page: in.Page, PerPage: in.PerPage}}, httpapi.Err(ctx, err)
		})

	// ---- Opções auxiliares ----
	xtag := []string{"Itens: opções auxiliares"}
	reg := func(id, method, path, summary string, status int) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: xtag, Security: sec, DefaultStatus: status}
	}
	huma.Register(api, reg("listar-unidades", http.MethodGet, "/unidades", "Listar unidades", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []Unidade }, error) {
			l, err := s.ListarUnidades(ctx)
			return &struct{ Body []Unidade }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("criar-unidade", http.MethodPost, "/unidades", "Criar unidade", 201),
		func(ctx context.Context, in *struct{ Body UnidadeInput }) (*struct{ Body Unidade }, error) {
			u, err := s.SalvarUnidade(ctx, uuid.Nil, in.Body)
			return &struct{ Body Unidade }{u}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("atualizar-unidade", http.MethodPut, "/unidades/{id}", "Atualizar unidade", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body UnidadeInput
		}) (*struct{ Body Unidade }, error) {
			u, err := s.SalvarUnidade(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body Unidade }{u}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("excluir-unidade", http.MethodDelete, "/unidades/{id}", "Excluir unidade", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirUnidade(ctx, uuid.MustParse(in.ID)))
		})

	huma.Register(api, reg("listar-grupos-produtos", http.MethodGet, "/grupos-produtos", "Listar grupos de produtos", 0),
		func(ctx context.Context, in *struct {
			Q string `query:"q"`
		}) (*struct{ Body []GrupoProduto }, error) {
			l, err := s.ListarGrupos(ctx, in.Q)
			return &struct{ Body []GrupoProduto }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("criar-grupo-produtos", http.MethodPost, "/grupos-produtos", "Criar grupo de produtos", 201),
		func(ctx context.Context, in *struct{ Body GrupoProdutoInput }) (*struct{ Body GrupoProduto }, error) {
			g, err := s.SalvarGrupo(ctx, uuid.Nil, in.Body)
			return &struct{ Body GrupoProduto }{g}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("atualizar-grupo-produtos", http.MethodPut, "/grupos-produtos/{id}", "Atualizar grupo de produtos", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body GrupoProdutoInput
		}) (*struct{ Body GrupoProduto }, error) {
			g, err := s.SalvarGrupo(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body GrupoProduto }{g}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("excluir-grupo-produtos", http.MethodDelete, "/grupos-produtos/{id}", "Excluir grupo (os itens ficam sem grupo)", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirGrupo(ctx, uuid.MustParse(in.ID)))
		})

	huma.Register(api, reg("listar-tabelas-preco", http.MethodGet, "/tabelas-preco", "Listar valores de venda (tabelas de preço)", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []TabelaPreco }, error) {
			l, err := s.ListarTabelas(ctx)
			return &struct{ Body []TabelaPreco }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("criar-tabela-preco", http.MethodPost, "/tabelas-preco", "Criar valor de venda", 201),
		func(ctx context.Context, in *struct{ Body TabelaPrecoInput }) (*struct{ Body TabelaPreco }, error) {
			t, err := s.SalvarTabela(ctx, uuid.Nil, in.Body)
			return &struct{ Body TabelaPreco }{t}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("atualizar-tabela-preco", http.MethodPut, "/tabelas-preco/{id}", "Atualizar valor de venda", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body TabelaPrecoInput
		}) (*struct{ Body TabelaPreco }, error) {
			t, err := s.SalvarTabela(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body TabelaPreco }{t}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("listar-regras-preco", http.MethodGet, "/tabelas-preco/{id}/regras", "Listar as regras de preço da tabela (OE-24)", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body []RegraPreco }, error) {
			l, err := s.ListarRegrasPreco(ctx, uuid.MustParse(in.ID))
			return &struct{ Body []RegraPreco }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("criar-regra-preco", http.MethodPost, "/tabelas-preco/{id}/regras", "Criar regra de preço (vigência, quantidade mínima, alcance)", 201),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body RegraPrecoInput
		}) (*struct{ Body RegraPreco }, error) {
			r, err := s.SalvarRegraPreco(ctx, uuid.MustParse(in.ID), uuid.Nil, in.Body)
			return &struct{ Body RegraPreco }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("atualizar-regra-preco", http.MethodPut, "/tabelas-preco/{id}/regras/{regra_id}", "Atualizar regra de preço", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			RegraID string `path:"regra_id" format:"uuid"`
			Body    RegraPrecoInput
		}) (*struct{ Body RegraPreco }, error) {
			r, err := s.SalvarRegraPreco(ctx, uuid.MustParse(in.ID), uuid.MustParse(in.RegraID), in.Body)
			return &struct{ Body RegraPreco }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("excluir-regra-preco", http.MethodDelete, "/tabelas-preco/{id}/regras/{regra_id}", "Excluir regra de preço", 204),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			RegraID string `path:"regra_id" format:"uuid"`
		}) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirRegraPreco(ctx, uuid.MustParse(in.ID), uuid.MustParse(in.RegraID)))
		})
	huma.Register(api, reg("resolver-preco", http.MethodGet, "/precos/resolver", "Preço do item para o cliente e a quantidade, já com as regras da tabela (OE-24)", 0),
		func(ctx context.Context, in *struct {
			ItemID     string `query:"item_id" format:"uuid"`
			ClienteID  string `query:"cliente_id" required:"false" doc:"Cliente (regras feitas para ele)"`
			Quantidade string `query:"quantidade" required:"false" doc:"Padrão 1"`
			TabelaID   string `query:"tabela_id" required:"false" doc:"Vazio: a padrão e as tabelas de uso por regras"`
			LojaID     string `query:"loja_id" required:"false"`
			Data       string `query:"data" required:"false" doc:"AAAA-MM-DD; vazio: hoje (Brasília)"`
		}) (*struct{ Body PrecoResolvido }, error) {
			r, err := s.ResolverPreco(ctx, in.ItemID, in.ClienteID, in.Quantidade, in.TabelaID, in.LojaID, in.Data)
			return &struct{ Body PrecoResolvido }{r}, httpapi.Err(ctx, err)
		})
	// OE-22: promoções e cupons que aplicam o preço no pedido
	huma.Register(api, reg("listar-promocoes", http.MethodGet, "/promocoes", "Listar promoções que aplicam preço no pedido (OE-22)", 0),
		func(ctx context.Context, in *FiltroPromocoes) (*httpapi.PageOutput[Promocao], error) {
			p, err := s.ListarPromocoes(ctx, *in)
			return &httpapi.PageOutput[Promocao]{Body: p}, httpapi.Err(ctx, err)
		})
	huma.Register(api, idempotencia.Marcar(reg("criar-promocao", http.MethodPost, "/promocoes", "Criar promoção (percentual, preço fixo, leve N pague M ou combo)", 201)),
		func(ctx context.Context, in *struct{ Body PromocaoInput }) (*struct{ Body Promocao }, error) {
			p, err := s.SalvarPromocao(ctx, uuid.Nil, in.Body)
			return &struct{ Body Promocao }{p}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("simular-promocoes", http.MethodPost, "/promocoes/simular", "Valor do pedido com as promoções e o cupom (não salva nada)", 0),
		func(ctx context.Context, in *struct{ Body SimularIn }) (*struct{ Body SimularOut }, error) {
			o, err := s.Simular(ctx, in.Body)
			return &struct{ Body SimularOut }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("obter-promocao", http.MethodGet, "/promocoes/{id}", "Ver promoção", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body Promocao }, error) {
			p, err := s.ObterPromocao(ctx, uuid.MustParse(in.ID))
			return &struct{ Body Promocao }{p}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("atualizar-promocao", http.MethodPut, "/promocoes/{id}", "Atualizar promoção", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body PromocaoInput
		}) (*struct{ Body Promocao }, error) {
			p, err := s.SalvarPromocao(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body Promocao }{p}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("excluir-promocao", http.MethodDelete, "/promocoes/{id}", "Excluir promoção (pedidos já salvos não são alterados)", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirPromocao(ctx, uuid.MustParse(in.ID)))
		})
	huma.Register(api, reg("listar-cupons", http.MethodGet, "/cupons", "Listar cupons de desconto (OE-22)", 0),
		func(ctx context.Context, in *FiltroCupons) (*httpapi.PageOutput[Cupom], error) {
			p, err := s.ListarCupons(ctx, *in)
			return &httpapi.PageOutput[Cupom]{Body: p}, httpapi.Err(ctx, err)
		})
	huma.Register(api, idempotencia.Marcar(reg("criar-cupom", http.MethodPost, "/cupons", "Criar cupom (código, validade e limite de usos)", 201)),
		func(ctx context.Context, in *struct{ Body CupomInput }) (*struct{ Body Cupom }, error) {
			c, err := s.SalvarCupom(ctx, uuid.Nil, in.Body)
			return &struct{ Body Cupom }{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("atualizar-cupom", http.MethodPut, "/cupons/{id}", "Atualizar cupom", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body CupomInput
		}) (*struct{ Body Cupom }, error) {
			c, err := s.SalvarCupom(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body Cupom }{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("excluir-cupom", http.MethodDelete, "/cupons/{id}", "Excluir cupom (só se nunca foi usado)", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirCupom(ctx, uuid.MustParse(in.ID)))
		})
	huma.Register(api, reg("excluir-tabela-preco", http.MethodDelete, "/tabelas-preco/{id}", "Excluir valor de venda", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirTabela(ctx, uuid.MustParse(in.ID)))
		})

	huma.Register(api, reg("listar-grades", http.MethodGet, "/grades", "Listar grades de variações", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []Grade }, error) {
			l, err := s.ListarGrades(ctx)
			return &struct{ Body []Grade }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("criar-grade", http.MethodPost, "/grades", "Criar grade", 201),
		func(ctx context.Context, in *struct{ Body GradeInput }) (*struct{ Body Grade }, error) {
			g, err := s.SalvarGrade(ctx, uuid.Nil, in.Body)
			return &struct{ Body Grade }{g}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("atualizar-grade", http.MethodPut, "/grades/{id}", "Atualizar grade", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body GradeInput
		}) (*struct{ Body Grade }, error) {
			g, err := s.SalvarGrade(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body Grade }{g}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("excluir-grades", http.MethodPost, "/grades/excluir", "Excluir grades (em massa)", 0),
		func(ctx context.Context, in *struct {
			Body struct {
				IDs []uuid.UUID `json:"ids" maxItems:"1000" minItems:"1"`
			}
		}) (*afetadosOut, error) {
			n, err := s.ExcluirGrades(ctx, in.Body.IDs)
			return afetados(n), httpapi.Err(ctx, err)
		})

	huma.Register(api, reg("listar-modelos-etiqueta", http.MethodGet, "/modelos-etiqueta", "Listar modelos de etiqueta", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []ModeloEtiqueta }, error) {
			l, err := s.ListarModelos(ctx)
			return &struct{ Body []ModeloEtiqueta }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("criar-modelo-etiqueta", http.MethodPost, "/modelos-etiqueta", "Criar modelo de etiqueta", 201),
		func(ctx context.Context, in *struct{ Body ModeloEtiquetaInput }) (*struct{ Body ModeloEtiqueta }, error) {
			m, err := s.SalvarModelo(ctx, uuid.Nil, in.Body)
			return &struct{ Body ModeloEtiqueta }{m}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("atualizar-modelo-etiqueta", http.MethodPut, "/modelos-etiqueta/{id}", "Atualizar modelo de etiqueta", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body ModeloEtiquetaInput
		}) (*struct{ Body ModeloEtiqueta }, error) {
			m, err := s.SalvarModelo(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body ModeloEtiqueta }{m}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("excluir-modelo-etiqueta", http.MethodDelete, "/modelos-etiqueta/{id}", "Excluir modelo de etiqueta", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirModelo(ctx, uuid.MustParse(in.ID)))
		})
}

func (t Tipo) nomeMin() string {
	if t == Servico {
		return "serviço"
	}
	return "produto"
}
