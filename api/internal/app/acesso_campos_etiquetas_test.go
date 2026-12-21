package app

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db"
)

// classePorNome: os nomes de campo que denunciam um dado sensível. Todo campo de resposta com um destes nomes precisa da etiqueta
// `sensivel` com a classe, ou o tipo precisa estar em tiposSemClasse com o motivo.
var classePorNome = func() map[string]string {
	m := map[string]string{}
	for classe, nomes := range map[string]string{
		"pessoal":  "cpf rg data_nascimento nascimento cpf_cnpj documento documento_formatado cliente_documento fornecedor_documento parte_documento condutor_cpf",
		"contato":  "cliente_fone telefone telefones celular celular1 celular2 whatsapp fax email emails logradouro cep endereco cliente_telefone cliente_email",
		"credito":  "limite_credito limite_em_uso limite_comprometido em_aberto",
		"bancario": "pix_chave chave_pix agencia",
		"custo":    "custo custo_unit custo_total custo_medio custo_final custo_atual lucro margem margem_pct",
		"comissao": "comissao comissao_pct comissao_valor comissao_prevista comissao_se_bater total_comissao",
	} {
		for _, n := range strings.Fields(nomes) {
			m[n] = classe
		}
	}
	return m
}()

// tiposSemClasse: tipos cujo campo com nome sensível não é dado pessoal de terceiro. Entrada nova aqui é decisão: diga o porquê.
var tiposSemClasse = map[string]string{
	// dados da própria empresa, das lojas e das suas integrações
	"Empresa": "empresa", "EmpresaDados": "empresa", "FiscalConfig": "empresa", "LojaGestao": "empresa", "ContaEmailConectada": "empresa",
	"ConfigPacote": "empresa", "ConfigSeguranca": "empresa", "EntradaXMLConfig": "empresa", "EntradaXMLEndereco": "empresa",
	// a própria conta de quem pergunta
	"Me": "própria conta", "Eu": "própria conta", "VerificacaoPendente": "própria conta", "ConfirmacaoEmail": "própria conta",
	"NotificacaoPreferencia": "própria conta", "IAResumoConfigResposta": "própria conta", "IAResumoUsuario": "própria conta",
	"IAMensagens": "própria conta", "CelularEstado": "própria conta", "CodigosDisponivelOut": "canais disponíveis", "ResumoEstado": "própria conta",
	// usuários do sistema nas telas de administração (config.grupos / config.usuarios)
	"AcessoPessoa": "usuários do sistema", "AcessoPessoaResumo": "usuários do sistema", "AdministradorSeguranca": "usuários do sistema",
	"GrupoUsuario": "usuários do sistema", "UsuarioAviso": "usuários do sistema", "RelAgendamentoPessoa": "usuários do sistema",
	// dado obrigatório do documento fiscal (§13.3: o documento é do cliente e segue a lei)
	"NotaDestinatario": "documento fiscal", "NotaLocal": "documento fiscal", "NotaTransporte": "documento fiscal", "DanfeParte": "documento fiscal",
	"DanfeTransporte": "documento fiscal", "TomadorServico": "documento fiscal", "MDFeCondutor": "documento fiscal",
	// páginas do próprio titular (link público) e base postal
	"PaginaConsentimentoEmail": "página do titular", "ContadorConviteInfo": "página do titular", "AssinaturaDoc": "página do titular",
	"PedidoPublico": "página do titular", "CEP": "base postal pública",
	// o boleto impresso é documento do cliente, como o DANFE (§13.3)
	"BoletoCedente": "documento do cliente (boleto impresso)", "BoletoPagador": "documento do cliente (boleto impresso)",
	// plataforma (dono do produto)
	"CustosPlataforma": "plataforma", "MargemPlano": "plataforma", "CustoEmpresa": "plataforma",
}

// nomesSuspeitos: nomes que ora são dado protegido, ora não. Na resposta, o campo precisa da etiqueta ou de uma linha em
// suspeitosSemClasse com o porquê.
var nomesSuspeitos = strings.Fields("limite em_uso comprometido fone celular telefone email documento agencia chave destino comissao conta para destinatario saldo_aberto")

var suspeitosSemClasse = map[string]string{
	"PacoteSeparacao.conta":                "nome da conta do canal de venda da própria empresa",
	"RepasseAdquirente.conta":              "conta bancária da própria empresa",
	"GoogleStatus.conta":                   "e-mail da conta que a própria empresa ligou",
	"DuasEtapasConfig.conta":               "a própria conta de quem pergunta",
	"ResultadoTesteEmail.destinatario":     "o e-mail de quem pediu o teste",
	"TesteTransporteEmailOut.destinatario": "o e-mail de quem pediu o teste",
	"MDFeNotaCarga.destinatario":           "documento fiscal (§13.3)",
	"PontoValor.para":                      "valor depois da mudança, não é contato",
	"EnviarResumoSaida.para":               "plataforma",
	"TransicaoNumeroWhatsApp.para":         "plataforma (estado do número)",
	"AgendaCamada.chave":                   "identificador, não é dado de pessoa (chave de recurso, de acesso fiscal, de agrupamento)",
	"LoteCarteira.chave":                   "identificador, não é dado de pessoa (chave de recurso, de acesso fiscal, de agrupamento)",
	"ContabApoioLinha.chave":               "identificador, não é dado de pessoa (chave de recurso, de acesso fiscal, de agrupamento)",
	"ContabEscopo.chave":                   "identificador, não é dado de pessoa (chave de recurso, de acesso fiscal, de agrupamento)",
	"ContadorConfig2FA.chave":              "identificador, não é dado de pessoa (chave de recurso, de acesso fiscal, de agrupamento)",
	"DREMes.chave":                         "identificador, não é dado de pessoa (chave de recurso, de acesso fiscal, de agrupamento)",
	"FluxoMes.chave":                       "identificador, não é dado de pessoa (chave de recurso, de acesso fiscal, de agrupamento)",
	"RepasseAdquirente.chave":              "identificador, não é dado de pessoa (chave de recurso, de acesso fiscal, de agrupamento)",
	"Danfe.chave":                          "identificador, não é dado de pessoa (chave de recurso, de acesso fiscal, de agrupamento)",
	"ImportacaoArquivo.chave":              "identificador, não é dado de pessoa (chave de recurso, de acesso fiscal, de agrupamento)",
	"MDFeDocumento.chave":                  "identificador, não é dado de pessoa (chave de recurso, de acesso fiscal, de agrupamento)",
	"MDFeItem.chave":                       "identificador, não é dado de pessoa (chave de recurso, de acesso fiscal, de agrupamento)",
	"MDFeNaoEncerrado.chave":               "identificador, não é dado de pessoa (chave de recurso, de acesso fiscal, de agrupamento)",
	"MDFeNotaCarga.chave":                  "identificador, não é dado de pessoa (chave de recurso, de acesso fiscal, de agrupamento)",
	"NotaCompra.chave":                     "identificador, não é dado de pessoa (chave de recurso, de acesso fiscal, de agrupamento)",
	"NotaFiscal.chave":                     "identificador, não é dado de pessoa (chave de recurso, de acesso fiscal, de agrupamento)",
	"NotaResumo.chave":                     "identificador, não é dado de pessoa (chave de recurso, de acesso fiscal, de agrupamento)",
	"ImportacaoNFSeArquivo.chave":          "identificador, não é dado de pessoa (chave de recurso, de acesso fiscal, de agrupamento)",
	"NotaServico.chave":                    "identificador, não é dado de pessoa (chave de recurso, de acesso fiscal, de agrupamento)",
	"NotaServicoResumo.chave":              "identificador, não é dado de pessoa (chave de recurso, de acesso fiscal, de agrupamento)",
	"AcessoLimiteEfetivoLinha.chave":       "identificador, não é dado de pessoa (chave de recurso, de acesso fiscal, de agrupamento)",
	"AcessoLimiteLinha.chave":              "identificador, não é dado de pessoa (chave de recurso, de acesso fiscal, de agrupamento)",
	"ChaveAPI.chave":                       "identificador, não é dado de pessoa (chave de recurso, de acesso fiscal, de agrupamento)",
	"IAResumoTipo.chave":                   "identificador, não é dado de pessoa (chave de recurso, de acesso fiscal, de agrupamento)",
	"CampoMigracao.chave":                  "identificador, não é dado de pessoa (chave de recurso, de acesso fiscal, de agrupamento)",
	"HistoricoGC.chave":                    "identificador, não é dado de pessoa (chave de recurso, de acesso fiscal, de agrupamento)",
	"RecursoGC.chave":                      "identificador, não é dado de pessoa (chave de recurso, de acesso fiscal, de agrupamento)",
	"PushCategoria.chave":                  "identificador, não é dado de pessoa (chave de recurso, de acesso fiscal, de agrupamento)",
	"CustoFixo.chave":                      "identificador, não é dado de pessoa (chave de recurso, de acesso fiscal, de agrupamento)",
	"RecursoPlataforma.chave":              "identificador, não é dado de pessoa (chave de recurso, de acesso fiscal, de agrupamento)",
	"Vencimento.chave":                     "identificador, não é dado de pessoa (chave de recurso, de acesso fiscal, de agrupamento)",
	"AcessoLinhaEfetiva.chave":             "identificador, não é dado de pessoa (chave de recurso, de acesso fiscal, de agrupamento)",
	"ChaveLimite.chave":                    "identificador, não é dado de pessoa (chave de recurso, de acesso fiscal, de agrupamento)",
	"CampoImport.chave":                    "identificador, não é dado de pessoa (chave de recurso, de acesso fiscal, de agrupamento)",
	"Permissao.chave":                      "identificador, não é dado de pessoa (chave de recurso, de acesso fiscal, de agrupamento)",
	"TipoLinhaTempo.chave":                 "identificador, não é dado de pessoa (chave de recurso, de acesso fiscal, de agrupamento)",
	"TipoAlertaSeguranca.chave":            "identificador, não é dado de pessoa (chave de recurso, de acesso fiscal, de agrupamento)",
	"AlcadaRegra.limite":                   "limite de alçada, de reajuste, de cartão da empresa ou de conciliação, não é crédito de cliente",
	"AprovacaoSituacao.limite":             "limite de alçada, de reajuste, de cartão da empresa ou de conciliação, não é crédito de cliente",
	"CartaoEmpresa.limite":                 "limite de alçada, de reajuste, de cartão da empresa ou de conciliação, não é crédito de cliente",
	"LoteConciliacao.limite":               "limite de alçada, de reajuste, de cartão da empresa ou de conciliação, não é crédito de cliente",
	"PreviaReajuste.limite":                "limite de alçada, de reajuste, de cartão da empresa ou de conciliação, não é crédito de cliente",
	"MotivoPerdaEstoque.em_uso":            "em uso = o cadastro de apoio tem registros ligados",
	"SituacaoCompra.em_uso":                "em uso = o cadastro de apoio tem registros ligados",
	"FinFormaPagamento.em_uso":             "em uso = o cadastro de apoio tem registros ligados",
	"FinPlanoConta.em_uso":                 "em uso = o cadastro de apoio tem registros ligados",
	"FinSituacao.em_uso":                   "em uso = o cadastro de apoio tem registros ligados",
	"MotivoPerda.em_uso":                   "em uso = o cadastro de apoio tem registros ligados",
	"SituacaoPedido.em_uso":                "em uso = o cadastro de apoio tem registros ligados",
	"ItemLote.destino":                     "destino de estoque, de conciliação, de migração ou URL da própria integração",
	"NotaFiscal.destino":                   "destino de estoque, de conciliação, de migração ou URL da própria integração",
	"LinhaConferencia.destino":             "destino de estoque, de conciliação, de migração ou URL da própria integração",
	"Devolucao.destino":                    "destino de estoque, de conciliação, de migração ou URL da própria integração",
	"DevolucaoResumo.destino":              "destino de estoque, de conciliação, de migração ou URL da própria integração",
	"EntregaDetalhe.destino":               "destino de estoque, de conciliação, de migração ou URL da própria integração",
	"MensagemFila.destino":                 "já sai mascarado do service",
	"LinkPortal.destino":                   "já sai mascarado do service",
	"CodigoEnvioOut.destino":               "já sai mascarado do service",
	"GrupoDuplicado.chave":                 "campo variável: o service mascara conforme o campo comparado ou o motivo do grupo",
	"MesclaCampo.chave":                    "campo variável: o service mascara conforme o campo comparado ou o motivo do grupo",
	"MesclaCampo.destino":                  "valor do campo comparado: o service mascara",
	"LimiteDoVendedor.chave":               "identificador, não é dado de pessoa (chave do limite no catálogo)",
}

// entradasSemEtiqueta: campo de entrada com o mesmo nome de um protegido da resposta da mesma rota, e que não é ele. Diga o porquê.
var entradasSemEtiqueta = map[string]string{
	"EnvioDocumentoInput.para":    "destino do envio; a máscara vale como vazio (destinoDigitado)",
	"EnvioPixInput.para":          "destino do envio; a máscara vale como vazio (destinoDigitado)",
	"EnvioBoletoInput.para":       "destino do envio; a máscara vale como vazio (destinoDigitado)",
	"ItemNFeInput.custo":          "cadastra o produto a partir da nota: não há valor gravado a manter",
	"ItemQtdInput.custo_unit":     "só cria movimentação; vazio usa o custo atual",
	"SimulacaoEntrada.custo":      "simulação: nada é gravado",
	"SituacaoVendaInput.situacao": "bloqueio de venda (liberado, espera, bloqueado), não a situação financeira",
	"PedidoInput.numero":          "número do documento, não de endereço",
	"ContabConviteInput.email":    "convite novo ao contador",
	"ContabConviteInput.telefone": "convite novo ao contador",
	"ProspeccaoInput.telefone":    "só cria a prospecção",
	"ProspeccaoInput.endereco":    "só cria a prospecção",
	"EnvioExtratoInput.para":      "destino do envio, conferido contra os e-mails do cadastro",
}

// gravacoesProtegidas: cada tipo de entrada com campo etiquetado e a função («pasta/arquivo.go Nome») que o salva chamando
// acesso.Preservar. Vazio em vez da função = a entrada só cria (não há valor gravado a manter); diga isso no motivo após «cria:».
var gravacoesProtegidas = map[string]string{
	"PessoaInput":        "cadastros/pessoas.go Criar",
	"PessoaEdicao":       "cadastros/pessoas.go Atualizar",
	"ItemInput":          "itens/itens.go salvarTx",
	"ItemEdicao":         "itens/itens.go salvarTx",
	"FuncionarioInput":   "cadastros/funcionarios.go SalvarFuncionario",
	"PedidoInput":        "vendas/pedidos.go salvar",
	"PedidoEdicao":       "vendas/pedidos.go salvar",
	"ContaBancariaInput": "financeiro/contas.go SalvarContaBancaria",
	"ChequeInput":        "cria: só lança cheque novo; a máscara é recusada por CriarCheque",
	"CotacaoInput":       "estoque/cotacoes.go preservarContatoCotacao",
	"CompraInput":        "estoque/compras.go preservarCustoCompra",
	"ClienteCampoInput":  "cria: cadastro novo em campo",
}

// generico diz se o campo é um mapa ou um valor sem tipo: o nome suspeito também vale para ele, porque o moldador não o percorre.
func generico(tp reflect.Type) bool {
	for tp.Kind() == reflect.Pointer || tp.Kind() == reflect.Slice || tp.Kind() == reflect.Array {
		tp = tp.Elem()
	}
	return tp.Kind() == reflect.Map || tp.Kind() == reflect.Interface
}

// TestAcessoCamposEtiquetas (PERM-17, §13.4): varre os tipos de resposta do OpenAPI e reprova campo de nome sensível sem etiqueta. Não usa
// banco: só monta a aplicação.
func TestAcessoCamposEtiquetas(t *testing.T) {
	a := New(config.Config{Env: "test", JWTSecret: "segredo-de-teste-com-tamanho-suficiente", UploadDir: t.TempDir(), ConsultasFake: true}, &db.DB{})
	doc := a.API.OpenAPI()
	reg := doc.Components.Schemas
	var raizes []reflect.Type
	for _, p := range doc.Paths {
		for _, op := range []*huma.Operation{p.Get, p.Post, p.Put, p.Patch, p.Delete} {
			if op == nil {
				continue
			}
			for status, r := range op.Responses {
				if !strings.HasPrefix(status, "2") {
					continue
				}
				for _, m := range r.Content {
					s := m.Schema
					for s != nil && s.Items != nil {
						s = s.Items
					}
					if s != nil && s.Ref != "" {
						raizes = append(raizes, reg.TypeFromRef(s.Ref))
					}
				}
			}
		}
	}
	vistos := map[reflect.Type]bool{}
	var faltam []string
	var andar func(tp reflect.Type)
	var campos func(dono, onde reflect.Type)
	andar = func(tp reflect.Type) {
		for tp != nil && (tp.Kind() == reflect.Pointer || tp.Kind() == reflect.Slice || tp.Kind() == reflect.Array || tp.Kind() == reflect.Map) {
			tp = tp.Elem()
		}
		if tp == nil || tp.Kind() != reflect.Struct || vistos[tp] {
			return
		}
		vistos[tp] = true
		campos(tp, tp)
	}
	campos = func(dono, onde reflect.Type) {
		for i := range onde.NumField() {
			f := onde.Field(i)
			nome, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			if f.Anonymous && nome == "" && f.Type.Kind() == reflect.Struct {
				campos(dono, f.Type)
				continue
			}
			if !f.IsExported() || nome == "-" {
				continue
			}
			andar(f.Type)
			classe := classePorNome[nome]
			if slices.Contains(nomesSuspeitos, nome) && (folha(f.Type) || generico(f.Type)) && f.Tag.Get("sensivel") == "" && tiposSemClasse[dono.Name()] == "" && tiposSemClasse[onde.Name()] == "" && suspeitosSemClasse[onde.Name()+"."+nome] == "" {
				faltam = append(faltam, strings.TrimPrefix(onde.PkgPath(), "nitrous/api/internal/")+" "+onde.Name()+" "+nome+" suspeito")
				continue
			}
			if classe == "" || !folha(f.Type) || tiposSemClasse[dono.Name()] != "" || tiposSemClasse[onde.Name()] != "" {
				continue
			}
			if got := f.Tag.Get("sensivel"); got == "" {
				faltam = append(faltam, strings.TrimPrefix(onde.PkgPath(), "nitrous/api/internal/")+" "+onde.Name()+" "+f.Name+" "+classe)
			}
		}
	}
	for _, r := range raizes {
		andar(r)
	}
	slices.Sort(faltam)
	faltam = slices.Compact(faltam)
	faltam = append(faltam, entradasSemProtecao(t, doc)...)
	if len(faltam) > 0 {
		t.Fatalf("campos de resposta com nome sensível e sem a etiqueta `sensivel` (pacote tipo campo classe):\n%s", strings.Join(faltam, "\n"))
	}
}

// entradasSemProtecao: o que a rota grava precisa ser tratado como o que ela mostra. Campo de entrada com o nome de um etiquetado nas
// respostas do mesmo recurso precisa da etiqueta (senão o vazio ou a máscara que a tela devolve apaga o valor), e a entrada com campo
// etiquetado precisa estar em gravacoesProtegidas com a função que chama acesso.Preservar.
func entradasSemProtecao(t *testing.T, doc *huma.OpenAPI) []string {
	reg := doc.Components.Schemas
	tipoDe := func(m map[string]*huma.MediaType) reflect.Type {
		mt := m["application/json"]
		if mt == nil || mt.Schema == nil {
			return nil
		}
		s := mt.Schema
		for s.Items != nil {
			s = s.Items
		}
		if s.Ref == "" {
			return nil
		}
		return reg.TypeFromRef(s.Ref)
	}
	var percorrer func(tp reflect.Type, visto map[reflect.Type]bool, ver func(dono reflect.Type, f reflect.StructField, nome string))
	percorrer = func(tp reflect.Type, visto map[reflect.Type]bool, ver func(reflect.Type, reflect.StructField, string)) {
		for tp != nil && (tp.Kind() == reflect.Pointer || tp.Kind() == reflect.Slice || tp.Kind() == reflect.Array || tp.Kind() == reflect.Map) {
			tp = tp.Elem()
		}
		if tp == nil || tp.Kind() != reflect.Struct || visto[tp] {
			return
		}
		visto[tp] = true
		for i := range tp.NumField() {
			f := tp.Field(i)
			nome, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			if f.Anonymous && nome == "" {
				percorrer(f.Type, visto, ver)
				continue
			}
			if !f.IsExported() || nome == "-" {
				continue
			}
			ver(tp, f, nome)
			percorrer(f.Type, visto, ver)
		}
	}
	raiz := func(p string) string { return strings.TrimSuffix(p, "/{id}") }
	mostrados := map[string]map[string]bool{} // recurso → nomes etiquetados
	ops := func(p *huma.PathItem) []*huma.Operation {
		return []*huma.Operation{p.Get, p.Post, p.Put, p.Patch}
	}
	for caminho, item := range doc.Paths {
		for _, op := range ops(item) {
			if op == nil {
				continue
			}
			for status, r := range op.Responses {
				if strings.HasPrefix(status, "2") {
					percorrer(tipoDe(r.Content), map[reflect.Type]bool{}, func(_ reflect.Type, f reflect.StructField, nome string) {
						if f.Tag.Get("sensivel") != "" {
							if mostrados[raiz(caminho)] == nil {
								mostrados[raiz(caminho)] = map[string]bool{}
							}
							mostrados[raiz(caminho)][nome] = true
						}
					})
				}
			}
		}
	}
	var faltam []string
	for caminho, item := range doc.Paths {
		for _, op := range ops(item) {
			if op == nil || op.RequestBody == nil {
				continue
			}
			tp := tipoDe(op.RequestBody.Content)
			if tp == nil {
				continue
			}
			marcado := false
			percorrer(tp, map[reflect.Type]bool{}, func(dono reflect.Type, f reflect.StructField, nome string) {
				switch {
				case f.Tag.Get("sensivel") != "":
					marcado = true
				case mostrados[raiz(caminho)][nome] && folha(f.Type) && entradasSemEtiqueta[dono.Name()+"."+nome] == "":
					faltam = append(faltam, "entrada "+strings.TrimPrefix(dono.PkgPath(), "nitrous/api/internal/")+" "+dono.Name()+" "+nome+" sem etiqueta ("+op.Method+" "+caminho+")")
				}
			})
			for tp.Kind() == reflect.Pointer || tp.Kind() == reflect.Slice {
				tp = tp.Elem()
			}
			if !marcado {
				continue
			}
			onde, ok := gravacoesProtegidas[tp.Name()]
			switch {
			case !ok:
				faltam = append(faltam, "entrada "+tp.Name()+" etiquetada e fora de gravacoesProtegidas ("+op.Method+" "+caminho+")")
			case !strings.HasPrefix(onde, "cria:") && !chamaPreservar(t, onde):
				faltam = append(faltam, "entrada "+tp.Name()+": "+onde+" não chama acesso.Preservar")
			}
		}
	}
	return faltam
}

// chamaPreservar confere, pela árvore do código, que a função chama acesso.Preservar.
func chamaPreservar(t *testing.T, onde string) bool {
	arquivo, funcao, _ := strings.Cut(onde, " ")
	f, err := parser.ParseFile(token.NewFileSet(), filepath.Join("..", arquivo), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	achou := false
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok && fd.Name.Name == funcao && fd.Body != nil {
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "Preservar" {
					achou = true
				}
				return true
			})
		}
	}
	return achou
}

// folha diz se o campo guarda o dado em si (texto, número, ponteiro ou lista deles); struct com campos próprios é varrido por dentro.
func folha(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Pointer, reflect.Slice:
		return folha(t.Elem())
	case reflect.Struct:
		for i := range t.NumField() {
			if t.Field(i).IsExported() {
				return false
			}
		}
		return true
	case reflect.Bool, reflect.Map, reflect.Interface, reflect.Array:
		return false
	}
	return true
}
