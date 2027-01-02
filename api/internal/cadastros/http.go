package cadastros

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/storage"
)

type FiltrosPessoa struct {
	httpapi.ListParams
	TipoPessoa string   `query:"tipo_pessoa" doc:"PF, PJ ou EX"`
	Ativo      string   `query:"ativo" doc:"true ou false"`
	VendedorID string   `query:"vendedor_id" doc:"Id do vendedor, ou «sem» para os cadastros sem vendedor (fila da carteira)"`
	EtiquetaID string   `query:"etiqueta_id" format:"uuid"`
	Cidade     string   `query:"cidade"`
	UF         string   `query:"uf"`
	Bairro     string   `query:"bairro"`
	Email      string   `query:"email"`
	Telefone   string   `query:"telefone"`
	Codigo     int64    `query:"codigo"`
	Situacao   string   `query:"situacao" doc:"novo, em_dia, a_vencer, atrasado"`
	Campo      []string `query:"campo,explode" maxItems:"20" doc:"Filtro por campo extra filtrável: id_do_campo:valor (repita para vários)"`

	VendaSituacao string `query:"venda_situacao" doc:"CAD-04 (liberado, em_espera, bloqueado), só clientes: situação para vender (considerando a data de liberação)"`

	IDs             string `query:"ids" maxLength:"4000" doc:"Só estes cadastros (ids separados por vírgula), com as mesmas permissões e o mesmo alcance da lista"`
	SemAnonimizados bool   `query:"sem_anonimizados" doc:"true deixa de fora os cadastros anonimizados a pedido do titular (LGPD)"`

	Compras       bool `query:"compras" doc:"Só clientes: traz em cada linha a última compra (exige vendas.vendas.ver) e o saldo vencido"`
	SemCompraDias int  `query:"sem_compra_dias" minimum:"0" maximum:"3650" doc:"Só clientes: quem já comprou e não compra há este número de dias; exige vendas.vendas.ver"`
}

func (f FiltrosPessoa) filtro() Filtro {
	return Filtro{Q: f.Q, Page: f.Page, PerPage: f.PerPage, Sort: f.Sort, Order: f.Order, TipoPessoa: f.TipoPessoa, Ativo: f.Ativo, VendedorID: f.VendedorID, EtiquetaID: f.EtiquetaID,
		Cidade: f.Cidade, UF: f.UF, Bairro: f.Bairro, Email: f.Email, Telefone: f.Telefone, Codigo: f.Codigo, Situacao: f.Situacao, VendaSituacao: f.VendaSituacao, Campos: f.Campo,
		IDsTexto: f.IDs, SemAnonimizados: f.SemAnonimizados, Compras: f.Compras, SemCompraDias: f.SemCompraDias}
}

type UploadIn struct {
	RawBody huma.MultipartFormFiles[struct {
		Arquivo huma.FormFile `form:"arquivo" required:"true"`
	}]
}

func arquivo(b []byte, nome, tipo string) *httpapi.FileOutput {
	return &httpapi.FileOutput{ContentType: tipo, ContentDisposition: httpapi.Disposicao("attachment", nome), Body: b}
}

const xlsxMime = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"

func (s *Service) Register(api huma.API, st storage.Storage) {
	s.registerGerais(api)
	s.registrarCampo(api)
	s.registrarCarteira(api) // CRM-G02
	s.registrarRevelar(api)  // PERM-17
	s.registerLogo(api, st)
	sec := httpapi.Bearer
	huma.Register(api, huma.Operation{OperationID: "listar-solicitacoes-titular", Method: http.MethodGet, Path: "/privacidade/solicitacoes", Summary: "Pedidos do titular (LGPD) já atendidos: relatórios e anonimizações, com o prazo de 15 dias",
		Tags: []string{"Cadastros: privacidade"}, Security: sec},
		func(ctx context.Context, in *FiltroSolicitacoes) (*httpapi.PageOutput[Solicitacao], error) {
			itens, total, err := s.Solicitacoes(ctx, *in)
			return &httpapi.PageOutput[Solicitacao]{Body: httpapi.Page[Solicitacao]{Items: itens, Total: total, Page: in.Page, PerPage: in.PerPage}}, httpapi.Err(ctx, err)
		})
	for _, papel := range Papeis {
		papel := papel
		base := "/" + papel.Plural()
		tag := []string{"Cadastros: " + papel.Nome() + "s"}
		op := func(id, method, path, summary string) huma.Operation {
			return huma.Operation{OperationID: id + "-" + papel.Plural(), Method: method, Path: path, Summary: summary, Tags: tag, Security: sec}
		}

		if papel == Cliente {
			s.registrarSituacaoVenda(api, op) // CAD-04
		}
		huma.Register(api, op("listar", http.MethodGet, base, "Listar "+papel.Plural()),
			func(ctx context.Context, in *FiltrosPessoa) (*httpapi.PageOutput[PessoaResumo], error) {
				if in.PerPage <= 0 {
					in.PerPage = s.db.PaginaPadrao(ctx)
				}
				itens, total, err := s.Listar(ctx, papel, in.filtro())
				return &httpapi.PageOutput[PessoaResumo]{Body: httpapi.Page[PessoaResumo]{Items: itens, Total: total, Page: in.Page, PerPage: in.PerPage}}, httpapi.Err(ctx, err)
			})
		huma.Register(api, op("letras", http.MethodGet, base+"/letras", "Quantos "+papel.Plural()+" há em cada letra (índice da lista com sort=agenda; mesmos filtros da lista, sem busca)"),
			func(ctx context.Context, in *FiltrosPessoa) (*struct{ Body LetrasDoCadastro }, error) {
				l, err := s.Letras(ctx, papel, in.filtro())
				return &struct{ Body LetrasDoCadastro }{l}, httpapi.Err(ctx, err)
			})
		huma.Register(api, op("resumo", http.MethodGet, base+"/resumo", "Totais por situação"),
			func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body Resumo }, error) {
				r, err := s.Resumo(ctx, papel)
				return &struct{ Body Resumo }{r}, httpapi.Err(ctx, err)
			})
		o := op("criar", http.MethodPost, base, "Criar "+string(papel))
		o.DefaultStatus = 201
		huma.Register(api, o, func(ctx context.Context, in *struct{ Body PessoaInput }) (*struct{ Body Pessoa }, error) {
			p, err := s.Criar(ctx, papel, in.Body)
			return &struct{ Body Pessoa }{p}, httpapi.Err(ctx, err)
		})
		huma.Register(api, op("obter", http.MethodGet, base+"/{id}", "Ver "+string(papel)),
			func(ctx context.Context, in *struct {
				httpapi.IDPath
				SemPedido string `query:"sem_pedido" format:"uuid" doc:"Só clientes: pedido em edição, que fica fora do crédito usado"`
			}) (*struct{ Body Pessoa }, error) {
				var pedido *uuid.UUID
				if id, err := uuid.Parse(in.SemPedido); err == nil {
					pedido = &id
				}
				p, err := s.ObterSemPedido(ctx, papel, uuid.MustParse(in.ID), pedido)
				return &struct{ Body Pessoa }{p}, httpapi.Err(ctx, err)
			})
		huma.Register(api, op("atualizar", http.MethodPut, base+"/{id}", "Atualizar "+string(papel)+" (substitui todos os dados)"),
			func(ctx context.Context, in *struct {
				httpapi.IDPath
				Body PessoaEdicao
			}) (*struct{ Body Pessoa }, error) {
				p, err := s.Atualizar(ctx, papel, uuid.MustParse(in.ID), in.Body)
				return &struct{ Body Pessoa }{p}, httpapi.Err(ctx, err)
			})
		o = op("excluir", http.MethodDelete, base+"/{id}", "Excluir "+string(papel))
		o.DefaultStatus = 204
		huma.Register(api, o, func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.Excluir(ctx, papel, uuid.MustParse(in.ID)))
		})
		huma.Register(api, op("acoes-em-massa", http.MethodPost, base+"/acoes-em-massa", "Ativar, inativar, excluir ou alterar o vendedor de vários"),
			func(ctx context.Context, in *struct{ Body AcaoEmMassa }) (*struct {
				Body struct {
					Afetados int `json:"afetados"`
				}
			}, error) {
				n, err := s.EmMassa(ctx, papel, in.Body)
				out := &struct {
					Body struct {
						Afetados int `json:"afetados"`
					}
				}{}
				out.Body.Afetados = n
				return out, httpapi.Err(ctx, err)
			})
		huma.Register(api, op("eventos", http.MethodGet, base+"/{id}/eventos", "Histórico de alterações"),
			func(ctx context.Context, in *httpapi.IDPath) (*httpapi.ListaOut[[]audit.Evento], error) {
				return httpapi.ComTeto(ctx, func(ctx context.Context) ([]audit.Evento, error) { return s.Eventos(ctx, papel, uuid.MustParse(in.ID)) })
			})
		huma.Register(api, op("duplicados", http.MethodGet, base+"/duplicados", "Possíveis duplicados (mesmo CPF/CNPJ, telefone ou nome parecido)"),
			func(ctx context.Context, in *struct {
				Limite int `query:"limite" minimum:"0" maximum:"500" doc:"Máximo de grupos (padrão 100)"`
			}) (*struct{ Body ListaDuplicados }, error) {
				l, err := s.Duplicados(ctx, papel, in.Limite)
				return &struct{ Body ListaDuplicados }{l}, httpapi.Err(ctx, err)
			})
		huma.Register(api, op("comparar-mesclagem", http.MethodGet, base+"/mesclar/comparar", "Comparar dois cadastros antes de mesclar (campo a campo e o que será transferido)"),
			func(ctx context.Context, in *struct {
				DestinoID string `query:"destino_id" format:"uuid" doc:"Cadastro mantido"`
				OrigemID  string `query:"origem_id" format:"uuid" doc:"Cadastro que será absorvido"`
			}) (*struct{ Body MesclaComparativo }, error) {
				d, err1 := uuid.Parse(in.DestinoID)
				o, err2 := uuid.Parse(in.OrigemID)
				if err1 != nil || err2 != nil {
					return nil, httpapi.Err(ctx, apperr.InvalidMsg("Informe destino_id e origem_id válidos."))
				}
				c, err := s.Comparar(ctx, papel, d, o)
				return &struct{ Body MesclaComparativo }{c}, httpapi.Err(ctx, err)
			})
		huma.Register(api, op("mesclar", http.MethodPost, base+"/mesclar", "Mesclar dois cadastros duplicados (não pode ser desfeito)"),
			func(ctx context.Context, in *struct{ Body MesclaEntrada }) (*struct{ Body MesclaResultado }, error) {
				r, err := s.Mesclar(ctx, papel, in.Body)
				return &struct{ Body MesclaResultado }{r}, httpapi.Err(ctx, err)
			})
		huma.Register(api, op("privacidade-relatorio", http.MethodPost, base+"/{id}/privacidade/relatorio", "Relatório de dados do titular (LGPD) em PDF ou JSON"),
			func(ctx context.Context, in *struct {
				httpapi.IDPath
				Body PrivacidadeEntrada
			}) (*RelatorioSaida, error) {
				r, err := s.Relatorio(ctx, papel, uuid.MustParse(in.ID), in.Body)
				if err != nil {
					return nil, httpapi.Err(ctx, err)
				}
				return arquivoRelatorio(r, in.Body.Formato)
			})
		huma.Register(api, op("privacidade-anonimizar", http.MethodPost, base+"/{id}/privacidade/anonimizar", "Anonimizar o cadastro a pedido do titular (LGPD; irreversível; quem tem nota emitida ou conta em aberto só tem o marketing bloqueado)"),
			func(ctx context.Context, in *struct {
				httpapi.IDPath
				Body AnonimizarEntrada
			}) (*struct{ Body AnonimizarResultado }, error) {
				r, err := s.Anonimizar(ctx, st, papel, uuid.MustParse(in.ID), in.Body)
				return &struct{ Body AnonimizarResultado }{r}, httpapi.Err(ctx, err)
			})
		huma.Register(api, op("pedir-exportacao", http.MethodPost, base+"/exportar/aprovacao", "Solicitar autorização para exportar a lista"),
			func(ctx context.Context, in *struct {
				FiltrosPessoa
				Body struct {
					Motivo string `json:"motivo" minLength:"1" maxLength:"300"`
				}
			}) (*struct{}, error) {
				_, _, err := s.Exportar(ctx, papel, in.filtro(), "xlsx", aprovacao.PedidoSaida{Motivo: in.Body.Motivo, Pedir: true})
				return nil, httpapi.Err(ctx, err)
			})
		huma.Register(api, op("exportar", http.MethodGet, base+"/exportar", "Exportar lista (xlsx ou csv)"),
			func(ctx context.Context, in *struct {
				FiltrosPessoa
				Formato string `query:"formato" enum:"xlsx,csv" default:"xlsx"`
				Motivo  string `header:"X-Motivo-Exportacao" maxLength:"3605"`
			}) (*httpapi.FileOutput, error) {
				b, nome, err := s.Exportar(ctx, papel, in.filtro(), in.Formato, aprovacao.PedidoSaida{Motivo: in.Motivo})
				if err != nil {
					return nil, httpapi.Err(ctx, err)
				}
				mime := xlsxMime
				if in.Formato == "csv" {
					mime = "text/csv; charset=utf-8"
				}
				return arquivo(b, nome, mime), nil
			})
		o = op("foto", http.MethodPut, base+"/{id}/foto", "Enviar foto (até 5 MB)")
		huma.Register(api, o, func(ctx context.Context, in *struct {
			httpapi.IDPath
			UploadIn
		}) (*struct{ Body Anexo }, error) {
			arq := in.RawBody.Data().Arquivo
			b, err := httpapi.LerUpload(arq, maxAnexo)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			a, err := s.SalvarArquivo(ctx, st, string(papel), uuid.MustParse(in.ID), arq.Filename, b, true)
			return &struct{ Body Anexo }{a}, httpapi.Err(ctx, err)
		})

		if papel != Transportadora {
			huma.Register(api, op("modelo-importacao", http.MethodGet, base+"/importacoes/modelo", "Baixar planilha modelo"),
				func(ctx context.Context, _ *httpapi.Empty) (*httpapi.FileOutput, error) {
					b, nome, err := s.ModeloPlanilha(papel)
					if err != nil {
						return nil, httpapi.Err(ctx, err)
					}
					return arquivo(b, nome, xlsxMime), nil
				})
			o = op("iniciar-importacao", http.MethodPost, base+"/importacoes", "Enviar planilha para importar (passo 1)")
			o.DefaultStatus = 201
			huma.Register(api, o, func(ctx context.Context, in *UploadIn) (*struct{ Body Importacao }, error) {
				arq := in.RawBody.Data().Arquivo
				b, err := httpapi.LerUpload(arq, MaxImportacao)
				if err != nil {
					return nil, httpapi.Err(ctx, err)
				}
				imp, err := s.IniciarImportacao(ctx, papel, arq.Filename, b)
				return &struct{ Body Importacao }{imp}, httpapi.Err(ctx, err)
			})
			huma.Register(api, op("historico-importacoes", http.MethodGet, base+"/importacoes", "Histórico de importações"),
				func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []Importacao }, error) {
					h, err := s.HistoricoImportacoes(ctx, papel)
					return &struct{ Body []Importacao }{h}, httpapi.Err(ctx, err)
				})
		}
	}

	tag := []string{"Cadastros: importação"}
	huma.Register(api, huma.Operation{OperationID: "obter-importacao", Method: http.MethodGet, Path: "/importacoes/{id}", Summary: "Ver importação", Tags: tag, Security: sec},
		func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body Importacao }, error) {
			i, err := s.ObterImportacao(ctx, uuid.MustParse(in.ID))
			return &struct{ Body Importacao }{i}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "mapear-importacao", Method: http.MethodPut, Path: "/importacoes/{id}/mapeamento", Summary: "Vincular colunas aos campos e conferir (passo 2 e 3)", Tags: tag, Security: sec},
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body struct {
				Mapeamento map[string]string `json:"mapeamento"`
			}
		}) (*struct{ Body Previa }, error) {
			p, err := s.MapearImportacao(ctx, uuid.MustParse(in.ID), in.Body.Mapeamento)
			return &struct{ Body Previa }{p}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "confirmar-importacao", Method: http.MethodPost, Path: "/importacoes/{id}/confirmar", Summary: "Importar as linhas válidas (passo 4)", Tags: tag, Security: sec},
		func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body Importacao }, error) {
			i, err := s.ConfirmarImportacao(ctx, uuid.MustParse(in.ID))
			return &struct{ Body Importacao }{i}, httpapi.Err(ctx, err)
		})

	huma.Register(api, huma.Operation{OperationID: "exportar-emails-clientes", Method: http.MethodGet, Path: "/clientes/exportar-emails", Summary: "Exportar e-mails dos clientes ativos (csv)", Tags: []string{"Cadastros: Clientes"}, Security: sec},
		func(ctx context.Context, in *struct {
			Motivo string `header:"X-Motivo-Exportacao" maxLength:"3605"`
		}) (*httpapi.FileOutput, error) {
			b, nome, err := s.ExportarEmails(ctx, aprovacao.PedidoSaida{Motivo: in.Motivo})
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return arquivo(b, nome, "text/csv; charset=utf-8"), nil
		})
	huma.Register(api, huma.Operation{OperationID: "pedir-exportacao-emails-clientes", Method: http.MethodPost, Path: "/clientes/exportar-emails/aprovacao", Summary: "Solicitar autorização para exportar os e-mails dos clientes", Tags: []string{"Cadastros: Clientes"}, Security: sec, DefaultStatus: 204},
		func(ctx context.Context, in *struct {
			Body struct {
				Motivo string `json:"motivo" minLength:"1" maxLength:"300"`
			}
		}) (*struct{}, error) {
			_, _, err := s.ExportarEmails(ctx, aprovacao.PedidoSaida{Motivo: in.Body.Motivo, Pedir: true})
			return nil, httpapi.Err(ctx, err)
		})

	// ---- Anexos (cadastros, pedidos, compras e cotações) ----
	atag := []string{"Cadastros: anexos"}
	type Alvo struct {
		Entidade   string `query:"entidade" enum:"cliente,fornecedor,transportadora,funcionario,pedido,lancamento,compra,cotacao,comunicado,contab_pendencia" required:"true"`
		EntidadeID string `query:"entidade_id" format:"uuid" required:"true"`
	}
	huma.Register(api, huma.Operation{OperationID: "listar-anexos", Method: http.MethodGet, Path: "/anexos", Summary: "Listar anexos de um cadastro", Tags: atag, Security: sec},
		func(ctx context.Context, in *Alvo) (*struct{ Body []Anexo }, error) {
			a, err := s.ListarAnexos(ctx, in.Entidade, uuid.MustParse(in.EntidadeID))
			return &struct{ Body []Anexo }{a}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "enviar-anexo", Method: http.MethodPost, Path: "/anexos", Summary: "Enviar anexo (até 5 MB; 10 MB nos de funcionário)", Tags: atag, Security: sec, DefaultStatus: 201},
		func(ctx context.Context, in *struct {
			Alvo
			UploadIn
		}) (*struct{ Body Anexo }, error) {
			arq := in.RawBody.Data().Arquivo
			b, err := httpapi.LerUpload(arq, int64(limiteAnexo(in.Entidade, false)))
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			a, err := s.SalvarArquivo(ctx, st, in.Entidade, uuid.MustParse(in.EntidadeID), arq.Filename, b, false)
			return &struct{ Body Anexo }{a}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "baixar-anexo", Method: http.MethodGet, Path: "/anexos/{id}", Summary: "Baixar anexo ou foto", Tags: atag, Security: sec},
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.ArquivoOut, error) {
			a, b, err := s.BaixarArquivo(ctx, st, uuid.MustParse(in.ID))
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return httpapi.ArquivoSeguro(b, a.Nome, a.Mime), nil
		})
	huma.Register(api, huma.Operation{OperationID: "excluir-anexo", Method: http.MethodDelete, Path: "/anexos/{id}", Summary: "Excluir anexo ou foto", Tags: atag, Security: sec, DefaultStatus: 204},
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			httpapi.VersaoQuery
		}) (*httpapi.VersaoHeader, error) {
			atual, err := s.ExcluirAnexo(ctx, st, uuid.MustParse(in.ID), in.VersaoEsperada())
			out := httpapi.HeaderVersao(atual)
			return &out, httpapi.Err(ctx, err)
		})

	// ---- Funcionários ----
	ftag := []string{"Cadastros: Funcionários"}
	fop := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: ftag, Security: sec}
	}
	huma.Register(api, fop("listar-funcionarios", http.MethodGet, "/funcionarios", "Listar funcionários"),
		func(ctx context.Context, in *struct {
			httpapi.ListParams
			Ativo   string `query:"ativo"`
			LojaID  string `query:"loja_id"`
			Acesso  string `query:"acesso" doc:"sim ou nao"`
			Bairro  string `query:"bairro"`
			GrupoID string `query:"grupo_id" doc:"Só quem tem este grupo de acesso"`
		}) (*httpapi.PageOutput[FuncionarioResumo], error) {
			if in.PerPage <= 0 {
				in.PerPage = s.db.PaginaPadrao(ctx)
			}
			itens, total, err := s.ListarFuncionarios(ctx, Filtro{Q: in.Q, Page: in.Page, PerPage: in.PerPage, Sort: in.Sort, Order: in.Order, Ativo: in.Ativo, Bairro: in.Bairro, GrupoID: in.GrupoID}, in.LojaID, in.Acesso)
			return &httpapi.PageOutput[FuncionarioResumo]{Body: httpapi.Page[FuncionarioResumo]{Items: itens, Total: total, Page: in.Page, PerPage: in.PerPage}}, httpapi.Err(ctx, err)
		})
	o := fop("criar-funcionario", http.MethodPost, "/funcionarios", "Criar funcionário")
	o.DefaultStatus = 201
	huma.Register(api, o, func(ctx context.Context, in *struct{ Body FuncionarioInput }) (*struct{ Body Funcionario }, error) {
		f, err := s.SalvarFuncionario(ctx, uuid.Nil, in.Body)
		return &struct{ Body Funcionario }{f}, httpapi.Err(ctx, err)
	})
	huma.Register(api, fop("obter-funcionario", http.MethodGet, "/funcionarios/{id}", "Ver funcionário"),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body Funcionario }, error) {
			f, err := s.ObterFuncionario(ctx, uuid.MustParse(in.ID))
			return &struct{ Body Funcionario }{f}, httpapi.Err(ctx, err)
		})
	huma.Register(api, fop("atualizar-funcionario", http.MethodPut, "/funcionarios/{id}", "Atualizar funcionário"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body FuncionarioInput
		}) (*struct{ Body Funcionario }, error) {
			f, err := s.SalvarFuncionario(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body Funcionario }{f}, httpapi.Err(ctx, err)
		})
	huma.Register(api, fop("obter-regras-venda-funcionario", http.MethodGet, "/funcionarios/{id}/regras-venda", "Regras de venda do funcionário (pedido mínimo, preço travado, parcelas, formas e tabelas)"),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body RegrasVenda }, error) {
			r, err := s.ObterRegrasVenda(ctx, uuid.MustParse(in.ID))
			return &struct{ Body RegrasVenda }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, fop("salvar-regras-venda-funcionario", http.MethodPut, "/funcionarios/{id}/regras-venda", "Definir as regras de venda do funcionário"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body RegrasVenda
		}) (*struct{ Body RegrasVenda }, error) {
			r, err := s.SalvarRegrasVenda(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body RegrasVenda }{r}, httpapi.Err(ctx, err)
		})
	for _, item := range []struct {
		acao, resumo string
		cancelar     bool
	}{
		{"reenviar", "Reenviar o código de troca de e-mail", false},
		{"cancelar", "Cancelar a troca de e-mail", true},
	} {
		op := fop(item.acao+"-email-funcionario", http.MethodPost, "/funcionarios/{id}/email/"+item.acao, item.resumo)
		op.DefaultStatus = 204
		huma.Register(api, op, func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.GerenciarTrocaEmail(ctx, uuid.MustParse(in.ID), item.cancelar))
		})
	}
	o = fop("excluir-funcionario", http.MethodDelete, "/funcionarios/{id}", "Excluir funcionário")
	o.DefaultStatus = 204
	// SEG-77: excluir desativa o acesso da pessoa: continua na somente leitura
	huma.Register(api, httpapi.SemGuardaPlano(o), func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
		return nil, httpapi.Err(ctx, s.ExcluirFuncionario(ctx, uuid.MustParse(in.ID)))
	})
	huma.Register(api, fop("eventos-funcionario", http.MethodGet, "/funcionarios/{id}/eventos", "Histórico do funcionário"),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.ListaOut[[]audit.Evento], error) {
			return httpapi.ComTeto(ctx, func(ctx context.Context) ([]audit.Evento, error) {
				return s.EventosFuncionario(ctx, uuid.MustParse(in.ID))
			})
		})
	huma.Register(api, fop("foto-funcionario", http.MethodPut, "/funcionarios/{id}/foto", "Enviar foto do funcionário"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			UploadIn
			httpapi.VersaoQuery
		}) (*struct{ Body Anexo }, error) {
			arq := in.RawBody.Data().Arquivo
			b, err := httpapi.LerUpload(arq, maxAnexo)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			a, err := s.SalvarArquivo(ctx, st, "funcionario", uuid.MustParse(in.ID), arq.Filename, b, true, in.VersaoEsperada())
			return &struct{ Body Anexo }{a}, httpapi.Err(ctx, err)
		})

	// ONB-03: a própria pessoa envia a foto dela (fluxo curto do convidado), sem a permissão de editar funcionários
	huma.Register(api, fop("enviar-minha-foto", http.MethodPut, "/meu-perfil/foto", "Enviar a própria foto (até 5 MB)"),
		func(ctx context.Context, in *struct{ UploadIn }) (*struct{ Body Anexo }, error) {
			arq := in.RawBody.Data().Arquivo
			b, err := httpapi.LerUpload(arq, maxAnexo)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			a, err := s.SalvarMinhaFoto(ctx, st, arq.Filename, b)
			return &struct{ Body Anexo }{a}, httpapi.Err(ctx, err)
		})

	// ---- Opções auxiliares ----
	xtag := []string{"Cadastros: opções auxiliares"}
	for _, a := range []struct {
		aux  Aux
		path string
		nome string
	}{{TiposContato, "/tipos-contato", "tipo de contato"}, {TiposEndereco, "/tipos-endereco", "tipo de endereço"}} {
		a := a
		huma.Register(api, huma.Operation{OperationID: "listar" + a.path, Method: http.MethodGet, Path: a.path, Summary: "Listar " + a.nome + "s", Tags: xtag, Security: sec},
			func(ctx context.Context, in *struct {
				Q string `query:"q"`
			}) (*struct{ Body []TipoAux }, error) {
				l, err := s.ListarAux(ctx, a.aux, in.Q)
				return &struct{ Body []TipoAux }{l}, httpapi.Err(ctx, err)
			})
		huma.Register(api, huma.Operation{OperationID: "criar" + a.path, Method: http.MethodPost, Path: a.path, Summary: "Criar " + a.nome, Tags: xtag, Security: sec, DefaultStatus: 201},
			func(ctx context.Context, in *struct{ Body TipoAuxInput }) (*struct{ Body TipoAux }, error) {
				t, err := s.SalvarAux(ctx, a.aux, uuid.Nil, in.Body)
				return &struct{ Body TipoAux }{t}, httpapi.Err(ctx, err)
			})
		huma.Register(api, huma.Operation{OperationID: "atualizar" + a.path, Method: http.MethodPut, Path: a.path + "/{id}", Summary: "Atualizar " + a.nome, Tags: xtag, Security: sec},
			func(ctx context.Context, in *struct {
				httpapi.IDPath
				Body TipoAuxInput
			}) (*struct{ Body TipoAux }, error) {
				t, err := s.SalvarAux(ctx, a.aux, uuid.MustParse(in.ID), in.Body)
				return &struct{ Body TipoAux }{t}, httpapi.Err(ctx, err)
			})
		huma.Register(api, huma.Operation{OperationID: "excluir" + a.path, Method: http.MethodDelete, Path: a.path + "/{id}", Summary: "Excluir " + a.nome, Tags: xtag, Security: sec, DefaultStatus: 204},
			func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
				return nil, httpapi.Err(ctx, s.ExcluirAux(ctx, a.aux, uuid.MustParse(in.ID)))
			})
	}
	huma.Register(api, huma.Operation{OperationID: "listar-campos-extras", Method: http.MethodGet, Path: "/campos-extras", Summary: "Listar campos extras", Tags: xtag, Security: sec},
		func(ctx context.Context, in *struct {
			Entidade string `query:"entidade" doc:"cliente, fornecedor, transportadora ou funcionario"`
		}) (*struct{ Body []CampoExtra }, error) {
			l, err := s.ListarCamposExtras(ctx, in.Entidade)
			return &struct{ Body []CampoExtra }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "criar-campo-extra", Method: http.MethodPost, Path: "/campos-extras", Summary: "Criar campo extra", Tags: xtag, Security: sec, DefaultStatus: 201},
		func(ctx context.Context, in *struct{ Body CampoExtraInput }) (*struct{ Body CampoExtra }, error) {
			c, err := s.SalvarCampoExtra(ctx, uuid.Nil, in.Body)
			return &struct{ Body CampoExtra }{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "atualizar-campo-extra", Method: http.MethodPut, Path: "/campos-extras/{id}", Summary: "Atualizar campo extra", Tags: xtag, Security: sec},
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body CampoExtraInput
		}) (*struct{ Body CampoExtra }, error) {
			c, err := s.SalvarCampoExtra(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body CampoExtra }{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "excluir-campo-extra", Method: http.MethodDelete, Path: "/campos-extras/{id}", Summary: "Excluir campo extra", Tags: xtag, Security: sec, DefaultStatus: 204},
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirCampoExtra(ctx, uuid.MustParse(in.ID)))
		})
}

// RelatorioSaida é o download do relatório do titular: dado pessoal, então nada de cache e nada de adivinhar o tipo.
type RelatorioSaida struct {
	ContentType        string `header:"Content-Type"`
	ContentDisposition string `header:"Content-Disposition"`
	CacheControl       string `header:"Cache-Control"`
	NoSniff            string `header:"X-Content-Type-Options"`
	Body               []byte
}

// arquivoRelatorio entrega o relatório do titular como arquivo (PDF por padrão, ou JSON).
func arquivoRelatorio(r RelatorioTitular, formato string) (*RelatorioSaida, error) {
	nome := fmt.Sprintf("dados-titular-%d", r.Titular.Codigo)
	tipo, ext := "application/pdf", ".pdf"
	var b []byte
	var err error
	if formato == "json" {
		tipo, ext = "application/json; charset=utf-8", ".json"
		b, err = json.MarshalIndent(r, "", "  ")
	} else {
		b, err = relatorioPDF(r)
	}
	return &RelatorioSaida{ContentType: tipo, ContentDisposition: httpapi.Disposicao("attachment", nome+ext), CacheControl: "no-store", NoSniff: "nosniff", Body: b}, err
}
