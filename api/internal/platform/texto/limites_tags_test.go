package texto_test

import (
	"reflect"
	"strconv"
	"testing"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/canais"
	"nitrous/api/internal/contabilidade"
	"nitrous/api/internal/estoque"
	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/fiscal/notasservico"
	"nitrous/api/internal/fiscal/pacote"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/vendas"
)

// TestLimitesDasTagsIguaisAsConstantes (SEG-33) garante que o número do teto mora só em platform/texto/limites.go: o
// `maxLength` da tag de cada campo de texto livre dos tipos de entrada (que vira o schema OpenAPI e vale na API) é igual à
// constante que o service usa em texto.Cabe (e que vale no MCP e na importação). Campo novo de texto livre entra na tabela.
func TestLimitesDasTagsIguaisAsConstantes(t *testing.T) {
	casos := []struct {
		tipo   any
		campos map[string]int
	}{
		{cadastros.PessoaInput{}, map[string]int{"Nome": texto.MaxNome, "RazaoSocial": texto.MaxRazaoSocial, "Email": texto.MaxEmail, "Telefone": texto.MaxTelefone,
			"Celular": texto.MaxTelefone, "Site": texto.MaxSite, "Observacoes": texto.MaxObservacoes}},
		// o cadastro do vendedor em campo embute PessoaInput: herda os mesmos campos
		{cadastros.ClienteCampoInput{}, map[string]int{"Nome": texto.MaxNome, "RazaoSocial": texto.MaxRazaoSocial, "Email": texto.MaxEmail, "Telefone": texto.MaxTelefone,
			"Celular": texto.MaxTelefone, "Site": texto.MaxSite, "Observacoes": texto.MaxObservacoes}},
		{cadastros.FuncionarioInput{}, map[string]int{"Nome": texto.MaxNome, "Email": texto.MaxEmail, "Telefone": texto.MaxTelefone, "Celular1": texto.MaxTelefone,
			"Celular2": texto.MaxTelefone, "Observacoes": texto.MaxObservacoes}},
		{itens.ItemInput{}, map[string]int{"Nome": texto.MaxNome, "Descricao": texto.MaxDescricaoItem}},
		{itens.ItemNFeInput{}, map[string]int{"Nome": texto.MaxNome}},
		{notas.NotaItemInput{}, map[string]int{"Descricao": texto.MaxDescricaoItem}},
		{estoque.CotacaoFornecedorInput{}, map[string]int{"Email": texto.MaxEmail, "Celular": texto.MaxTelefone}},
		{estoque.RecebimentoInput{}, map[string]int{"Observacao": texto.MaxObservacaoRecebimento}},
		// SEG-35: campos aninhados dos cadastros e de apoio. Os campos só de leitura (tipo_nome, nome do fornecedor do item, nome do
		// componente) ficam de fora de propósito: o Huma ignora readOnly na entrada e o service não grava o que vem neles.
		{cadastros.PessoaInput{}, map[string]int{"Responsavel": texto.MaxNome, "Fax": texto.MaxTelefone}},
		{cadastros.ClienteCampoInput{}, map[string]int{"Responsavel": texto.MaxNome, "Fax": texto.MaxTelefone}},
		{cadastros.Endereco{}, map[string]int{"Logradouro": texto.MaxEndereco, "Numero": texto.MaxNumeroEndereco, "Complemento": texto.MaxComplemento,
			"Bairro": texto.MaxEndereco, "Cidade": texto.MaxEndereco}},
		{cadastros.Contato{}, map[string]int{"Nome": texto.MaxContatoNome, "Valor": texto.MaxContatoValor, "Observacao": texto.MaxTextoCurto}},
		{itens.ItemInput{}, map[string]int{"CodigoBarras": texto.MaxCodigoBarras}},
		{itens.Variacao{}, map[string]int{"Variacao": texto.MaxRotulo, "CodigoBarras": texto.MaxCodigoBarras}},
		{itens.CampoEtiqueta{}, map[string]int{"Texto": texto.MaxTextoCurto}},
		{itens.SimularIn{}, map[string]int{"CupomCodigo": texto.MaxCodigoCupom}},
		{vendas.PedidoInput{}, map[string]int{"CupomCodigo": texto.MaxCodigoCupom}},
		{vendas.ParcelaPedidoInput{}, map[string]int{"ValeCodigo": texto.MaxCodigoVale}},
		{canais.PublicarAnuncioIn{}, map[string]int{"Titulo": texto.MaxTituloAnuncio}},
		{contabilidade.ContadorAceitarInput{}, map[string]int{"Telefone": texto.MaxTelefone}},
		{pacote.EntradaConfig{}, map[string]int{"Email": texto.MaxEmail, "CopiaPara": texto.MaxEmail}},
		{pacote.EntradaEnvio{}, map[string]int{"Para": texto.MaxEmail, "CopiaPara": texto.MaxEmail}},
		{pacote.EntradaPacote{}, map[string]int{"EnviarPara": texto.MaxEmail, "CopiaPara": texto.MaxEmail}},
		{notas.InutilizacaoInput{}, map[string]int{"Justificativa": texto.MaxJustificativa}},
		{notas.EmissaoSVCInput{}, map[string]int{"Justificativa": texto.MaxJustificativaContingencia}},
		// SEG-36: endereço e destinatário das notas, do pedido e do funcionário (36 campos). Os mesmos tetos do endereço do cadastro.
		{notas.NotaDestinatario{}, map[string]int{"Nome": texto.MaxRazaoSocial, "Logradouro": texto.MaxEndereco, "Numero": texto.MaxNumeroEndereco,
			"Complemento": texto.MaxComplemento, "Bairro": texto.MaxEndereco, "Cidade": texto.MaxEndereco, "Telefone": texto.MaxTelefone, "Email": texto.MaxEmail}},
		{notasservico.TomadorServico{}, map[string]int{"Nome": texto.MaxRazaoSocial, "Logradouro": texto.MaxEndereco, "Numero": texto.MaxNumeroEndereco,
			"Complemento": texto.MaxComplemento, "Bairro": texto.MaxEndereco, "Cidade": texto.MaxEndereco, "Telefone": texto.MaxTelefone, "Email": texto.MaxEmail}},
		{notas.NotaLocal{}, map[string]int{"Logradouro": texto.MaxEndereco, "Numero": texto.MaxNumeroEndereco, "Complemento": texto.MaxComplemento,
			"Bairro": texto.MaxEndereco, "Cidade": texto.MaxEndereco, "Telefone": texto.MaxTelefone}},
		{notas.NotaTransporte{}, map[string]int{"Nome": texto.MaxNome, "Endereco": texto.MaxEndereco, "Cidade": texto.MaxEndereco}},
		{notas.NotaVolume{}, map[string]int{"Marca": texto.MaxRotulo}},
		{vendas.EnderecoEntrega{}, map[string]int{"Logradouro": texto.MaxEndereco, "Numero": texto.MaxNumeroEndereco, "Complemento": texto.MaxComplemento,
			"Bairro": texto.MaxEndereco, "Cidade": texto.MaxEndereco}},
		{cadastros.EnderecoSimples{}, map[string]int{"Logradouro": texto.MaxEndereco, "Numero": texto.MaxNumeroEndereco, "Complemento": texto.MaxComplemento,
			"Bairro": texto.MaxEndereco, "Cidade": texto.MaxEndereco}},
	}
	for _, c := range casos {
		rt := reflect.TypeOf(c.tipo)
		t.Run(rt.String(), func(t *testing.T) {
			for campo, quer := range c.campos {
				sf, ok := rt.FieldByName(campo)
				if !ok {
					t.Errorf("%s: campo %s não existe", rt, campo)
					continue
				}
				tag, ok := sf.Tag.Lookup("maxLength")
				if !ok {
					t.Errorf("%s.%s: falta maxLength:%q na tag", rt, campo, strconv.Itoa(quer))
					continue
				}
				if tag != strconv.Itoa(quer) {
					t.Errorf("%s.%s: maxLength=%s, a constante vale %d", rt, campo, tag, quer)
				}
			}
		})
	}
}
