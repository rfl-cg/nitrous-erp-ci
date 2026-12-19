package app

import (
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
		"contato":  "telefone telefones celular celular1 celular2 whatsapp fax email emails logradouro cep endereco cliente_telefone cliente_email",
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
	"PedidoPublico": "página do titular", "BoletoPagador": "boleto do próprio pagador", "CEP": "base postal pública",
	// plataforma (dono do produto)
	"CustosPlataforma": "plataforma", "MargemPlano": "plataforma", "CustoEmpresa": "plataforma",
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
	if len(faltam) > 0 {
		t.Fatalf("campos de resposta com nome sensível e sem a etiqueta `sensivel` (pacote tipo campo classe):\n%s", strings.Join(faltam, "\n"))
	}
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
