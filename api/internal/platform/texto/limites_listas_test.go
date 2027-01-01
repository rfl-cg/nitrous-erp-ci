package texto_test

import (
	"reflect"
	"strconv"
	"testing"

	"nitrous/api/internal/agenda"
	"nitrous/api/internal/aprovacaomcp"
	"nitrous/api/internal/avisos"
	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/canais"
	"nitrous/api/internal/cobranca"
	"nitrous/api/internal/contabilidade"
	"nitrous/api/internal/cupons"
	"nitrous/api/internal/estoque"
	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/fiscal/pacote"
	"nitrous/api/internal/iam"
	"nitrous/api/internal/iaresumo"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/migracao"
	"nitrous/api/internal/painel"
	"nitrous/api/internal/plataforma"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/preferencias"
	"nitrous/api/internal/relatorios"
	"nitrous/api/internal/relatorios/agendados"
	"nitrous/api/internal/vendas"
)

// TestLimitesDasListasIguaisAsConstantes (SEG-37) é o irmão do TestLimitesDasTagsIguaisAsConstantes para as listas: o maxItems da
// tag de cada lista de entrada (que vira o schema OpenAPI e vale na API) é igual à constante de platform/texto/limites.go que o
// service usa em texto.CabeLista (e que vale no MCP e na importação). Lista nova de entrada entra na tabela, com o teto escolhido
// (o scripts/check-teto-listas.mjs reprova a lista de entrada sem maxItems).
func TestLimitesDasListasIguaisAsConstantes(t *testing.T) {
	casos := []struct {
		tipo   any
		campos map[string]int
	}{
		{agenda.AgendaPreferencias{}, map[string]int{"CamadasOcultas": texto.MaxOpcoes}},
		{agendados.RelAgendamentoEntrada{}, map[string]int{"Colunas": texto.MaxColunas, "Destinatarios": texto.MaxDestinatarios}},
		{aprovacaomcp.McpConfigInput{}, map[string]int{"Regras": texto.MaxLinhasFilho}},
		{avisos.AvisoEmail{}, map[string]int{"Destinatarios": texto.MaxDestinatarios}},
		{avisos.EntradaAvisos{}, map[string]int{"Avisos": texto.MaxLinhasFilho}},
		{cadastros.CampoExtraInput{}, map[string]int{"Opcoes": texto.MaxOpcoes}},
		{cadastros.FuncionarioInput{}, map[string]int{"Lojas": texto.MaxLojas}},
		{cadastros.Horario{}, map[string]int{"Dias": texto.MaxOpcoes}},
		{cadastros.PessoaInput{}, map[string]int{"Enderecos": texto.MaxLinhasFilho, "Contatos": texto.MaxLinhasFilho}},
		{cadastros.RegrasVenda{}, map[string]int{"Formas": texto.MaxOpcoes, "Tabelas": texto.MaxOpcoes}},
		{canais.ConfigPedidosCanal{}, map[string]int{"StatusMapa": texto.MaxLinhasFilho}},
		{canais.PublicarAnuncioIn{}, map[string]int{"FotoIDs": texto.MaxLinhasFilho, "Atributos": texto.MaxLinhasFilho}},
		{canais.VincularAnuncioIn{}, map[string]int{"Variacoes": texto.MaxVariacoes}},
		{cobranca.AlteracoesCobranca{}, map[string]int{"Lojas": texto.MaxLojas}},
		{contabilidade.ContabConviteInput{}, map[string]int{"Escopos": texto.MaxEscopos, "Lojas": texto.MaxLojas}},
		{contabilidade.ContabEscoposInput{}, map[string]int{"Escopos": texto.MaxEscopos}},
		{contabilidade.ContabParamsContrib{}, map[string]int{"RegrasF100": texto.MaxLinhasFilho}},
		{cupons.CupomNitrousEntrada{}, map[string]int{"Planos": texto.MaxOpcoes}},
		{estoque.CompraInput{}, map[string]int{"Parcelas": texto.MaxParcelas}},
		{estoque.ConfigEstoqueBase{}, map[string]int{"DocColunas": texto.MaxColunas, "ConferenciaCegaLojas": texto.MaxLojas, "ReservaLojas": texto.MaxLojas}},
		{estoque.FiltroDesempenhoLista{}, map[string]int{"FornecedorIDs": texto.MaxIDsLote}},
		{estoque.SituacaoCompraInput{}, map[string]int{"GruposBloqueados": texto.MaxOpcoes}},
		{financeiro.ContaBancariaInput{}, map[string]int{"LojaIDs": texto.MaxLojas}},
		{financeiro.FinCategoriaDREInput{}, map[string]int{"ContaIDs": texto.MaxIDsLote}},
		{financeiro.FinSituacaoInput{}, map[string]int{"GruposBloqueados": texto.MaxOpcoes}},
		{financeiro.LancamentoAnotacaoInput{}, map[string]int{"Mencoes": texto.MaxDestinatarios}},
		{financeiro.LancamentoInput{}, map[string]int{"Rateio": texto.MaxLinhasFilho}},
		{financeiro.LancamentoParcelamentoInput{}, map[string]int{"Itens": texto.MaxParcelas}},
		{iam.PoliticaExportada{}, map[string]int{"Grupos": texto.MaxGruposPolitica}},
		{iam.SimuladorSujeito{}, map[string]int{"Grupos": texto.MaxGruposSimulacao}},
		{iam.ChaveInput{}, map[string]int{"Escopos": texto.MaxEscopos}},
		{iam.CadastroInput{}, map[string]int{"Servicos": texto.MaxOpcoes}},
		{iam.AcessoAjustesInput{}, map[string]int{"Ajustes": texto.MaxPermissoes}},
		{iam.AcessoGruposInput{}, map[string]int{"Grupos": texto.MaxOpcoes}},
		{iam.GrupoInput{}, map[string]int{"Permissoes": texto.MaxPermissoes, "Negadas": texto.MaxPermissoes}},
		{iaresumo.IAResumoConfig{}, map[string]int{"DiasSemana": texto.MaxOpcoes, "Tipos": texto.MaxOpcoes, "Destinatarios": texto.MaxDestinatarios}},
		{itens.AjustePrecos{}, map[string]int{"IDs": texto.MaxIDsLote}},
		{itens.ConfigEtiqueta{}, map[string]int{"Campos": texto.MaxColunas}},
		{itens.GradeInput{}, map[string]int{"Valores": texto.MaxOpcoes}},
		{itens.GrupoProdutoInput{}, map[string]int{"RegrasFiscais": texto.MaxLinhasFilho}},
		{itens.ItemInput{}, map[string]int{"RegrasFiscais": texto.MaxLinhasFilho, "Precos": texto.MaxLinhasFilho, "Lojas": texto.MaxLojas, "Fornecedores": texto.MaxLinhasFilho, "Componentes": texto.MaxLinhasFilho, "Variacoes": texto.MaxVariacoes}},
		{itens.PromocaoInput{}, map[string]int{"Lojas": texto.MaxLojas}},
		{plataforma.IdeiaEdicao{}, map[string]int{"Empresas": texto.MaxOpcoes}},
		{plataforma.PlanoEntrada{}, map[string]int{"Modulos": texto.MaxOpcoes}},
		{itens.TabelaPrecoInput{}, map[string]int{"Lojas": texto.MaxLojas}},
		{itens.Variacao{}, map[string]int{"Estoque": texto.MaxLojas, "FotosProprias": texto.MaxLinhasFilho}},
		{migracao.ExecucaoGCInput{}, map[string]int{"Recursos": texto.MaxOpcoes}},
		{notas.NaturezaOperacaoInput{}, map[string]int{"PadroesPorLoja": texto.MaxLojas, "Lojas": texto.MaxLojas}},
		{notas.NotaInput{}, map[string]int{"Pagamentos": texto.MaxPagamentosNota, "NFeReferenciadas": texto.MaxNFeReferenciadas}},
		{notas.RegraTributacao{}, map[string]int{"UFs": texto.MaxOpcoes}},
		{pacote.EntradaConfig{}, map[string]int{"LojaIDs": texto.MaxLojas}},
		{pacote.EntradaPacote{}, map[string]int{"LojaIDs": texto.MaxLojas}},
		{painel.PainelDadosEntrada{}, map[string]int{"Lojas": texto.MaxLojas}},
		{preferencias.ConfigVisaoLista{}, map[string]int{"Colunas": texto.MaxColunas}},
		{relatorios.DefPersonalizado{}, map[string]int{"Colunas": texto.MaxColunas, "Agrupar": texto.MaxColunas, "Formulas": texto.MaxLinhasFilho}},
		{relatorios.PersonalizadoEntrada{}, map[string]int{"Grupos": texto.MaxOpcoes}},
		{vendas.AnotacaoPedidoInput{}, map[string]int{"Mencoes": texto.MaxDestinatarios}},
		{vendas.ConfigCampo{}, map[string]int{"GruposSemEstoque": texto.MaxOpcoes}},
		{vendas.ConfigVendasBase{}, map[string]int{"ColunasOrcamento": texto.MaxColunas, "ColunasVenda": texto.MaxColunas}},
		{vendas.FecharComissoesInput{}, map[string]int{"VendedorIDs": texto.MaxIDsLote}},
		{vendas.PedidoInput{}, map[string]int{"Parcelas": texto.MaxParcelas}},
		{vendas.PedidoItemInput{}, map[string]int{"Lotes": texto.MaxLinhasFilho}},
		{vendas.SituacaoPedidoInput{}, map[string]int{"GruposBloqueados": texto.MaxOpcoes}},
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
				if sf.Type.Kind() != reflect.Slice {
					t.Errorf("%s.%s não é uma lista", rt, campo)
					continue
				}
				tag, ok := sf.Tag.Lookup("maxItems")
				if !ok {
					t.Errorf("%s.%s: falta maxItems:%q na tag", rt, campo, strconv.Itoa(quer))
					continue
				}
				if tag != strconv.Itoa(quer) {
					t.Errorf("%s.%s: maxItems=%s, a constante vale %d", rt, campo, tag, quer)
				}
			}
		})
	}
}
