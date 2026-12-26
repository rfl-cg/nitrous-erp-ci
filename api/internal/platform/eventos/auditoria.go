package eventos

import (
	"context"
	"encoding/json"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// A auditoria (platform/audit) já passa por todos os pontos onde o negócio muda. Em vez de repetir ~30 chamadas
// espalhadas pelos módulos, audit.Log chama DeAuditoria: se (entidade, ação) tem tipo no catálogo, o evento é
// publicado na mesma transação. Custo para o resto: uma consulta a mapa. Os eventos que precisam de dados que a
// auditoria não tem (ex.: estoque abaixo do mínimo) são publicados direto, com Publicar.
//
// Fora do alcance de propósito: audit.Comando (as gravações em lote da migração de dados não geram enxurrada de eventos).

type regra struct {
	tipo   string            // tipo fixo
	porKey string            // se preenchido, o tipo sai de tipos[carga[porKey]]
	tipos  map[string]string // valor da chave → tipo
	campos []string          // chaves de "dados" da auditoria copiadas para a carga ("de" ou "de:para"); só estas passam
	ler    func(ctx context.Context, tx pgx.Tx, id uuid.UUID) (map[string]any, error)
}

func fixo(tipo string, campos ...string) regra { return regra{tipo: tipo, campos: campos} }

func porEtapa(orc, venda string, campos ...string) regra {
	return regra{porKey: "etapa", tipos: map[string]string{"orcamento": orc, "venda": venda}, campos: campos, ler: lerPedido}
}

func com(r regra, l func(context.Context, pgx.Tx, uuid.UUID) (map[string]any, error)) regra {
	r.ler = l
	return r
}

var deAuditoria = func() map[string]regra {
	m := map[string]regra{}
	// vendas
	m["pedido:criado"] = porEtapa(OrcamentoCriado, VendaCriada)
	m["pedido:atualizado"] = porEtapa(OrcamentoAtualizado, VendaAtualizada)
	m["pedido:situacao_alterada"] = porEtapa(OrcamentoSituacaoAlterada, VendaSituacaoAlterada, "de", "para")
	m["pedido:venda_gerada"] = com(fixo(VendaGerada, "numero_venda", "situacao"), lerPedido)
	m["pedido:excluido"] = porEtapa(OrcamentoExcluido, VendaExcluida)
	m["pedido:venda_excluida"] = com(fixo(VendaRevertidaParaOrcamento, "numero_venda", "volta_orcamento"), lerPedido)
	m["devolucao:criada"] = com(fixo(DevolucaoCriada, "codigo", "venda", "tipo", "valor"), lojaDe("devolucoes", "loja_id"))
	// fiscal
	for acao, tipo := range map[string]string{"autorizada": NotaAutorizada, "autorizada_apos_substituicao": NotaAutorizada, "rejeitada": NotaRejeitada, "denegada": NotaDenegada, "cancelada": NotaCancelada} {
		m["nota_fiscal:"+acao] = com(fixo(tipo, "motivo"), lerNotaFiscal)
	}
	m["nota_servico:aprovada"] = com(fixo(NotaAutorizada), lerNotaServico)
	m["nota_servico:reprovada"] = com(fixo(NotaRejeitada, "motivo"), lerNotaServico)
	m["nota_servico:denegada"] = com(fixo(NotaDenegada, "motivo"), lerNotaServico)
	m["nota_servico:cancelada"] = com(fixo(NotaCancelada), lerNotaServico)
	m["nota_servico:substituida"] = com(fixo(NotaCancelada), lerNotaServico) // cancelada por substituição: para quem escuta, deixou de valer
	m["nota_compra:importada"] = com(fixo(NotaCompraRecebida), lerNotaCompra)
	m["fiscal_loja:certificado_enviado"] = com(fixo(CertificadoEnviado, "valido_ate"), lojaPropria)
	m["fiscal_loja:certificado_removido"] = com(fixo(CertificadoRemovido), lojaPropria)
	// compras e estoque
	m["compra:criado"] = com(fixo(CompraCriada), lerCompra)
	m["compra:atualizado"] = com(fixo(CompraAtualizada), lerCompra)
	m["compra:situacao_alterada"] = com(fixo(CompraSituacaoAlterada, "de", "para"), lerCompra)
	m["compra:excluido"] = com(fixo(CompraExcluida), lerCompra)
	m["ajuste_estoque:criado"] = fixo(EstoqueAjustado, "numero", "tipo", "itens")
	m["transferencia:criado"] = com(fixo(EstoqueTransferido, "numero", "origem", "destino", "itens"), lojaDe("transferencias", "loja_origem_id"))
	// financeiro
	m["lancamento:criado"] = com(fixo(LancamentoCriado), lerLancamento)
	m["lancamento:atualizado"] = com(fixo(LancamentoAtualizado), lerLancamento)
	m["lancamento:cancelado"] = com(fixo(LancamentoCancelado), lerLancamento)
	m["lancamento:excluido"] = com(fixo(LancamentoExcluido), lerLancamento)
	m["lancamento:baixa"] = com(fixo(PagamentoBaixado, "valor:valor_baixa", "parcial", "data"), lerLancamento)
	m["lancamento:baixa_estornada"] = com(fixo(PagamentoEstornado), lerLancamento)
	m["boleto:pago"] = com(fixo(BoletoPago, "data", "valor_pago"), lojaDe("boletos", "loja_id"))
	// cadastros e itens (a auditoria usa o papel/tipo como entidade)
	for _, p := range []struct{ papel, criado, atualizado, excluido string }{
		{"cliente", ClienteCriado, ClienteAtualizado, ClienteExcluido},
		{"fornecedor", FornecedorCriado, FornecedorAtualizado, FornecedorExcluido},
		{"transportadora", TransportadoraCriada, TransportadoraAtualizada, TransportadoraExcluida},
	} {
		m[p.papel+":criado"] = com(fixo(p.criado), lerPessoa)
		m[p.papel+":atualizado"] = com(fixo(p.atualizado), lerPessoa)
		m[p.papel+":excluido"] = com(fixo(p.excluido), lerPessoa)
	}
	for _, p := range []struct{ tipo, criado, atualizado, excluido string }{
		{"produto", ProdutoCriado, ProdutoAtualizado, ProdutoExcluido},
		{"servico", ServicoCriado, ServicoAtualizado, ServicoExcluido},
	} {
		m[p.tipo+":criado"] = com(fixo(p.criado), lerItem)
		m[p.tipo+":atualizado"] = com(fixo(p.atualizado), lerItem)
		m[p.tipo+":excluido"] = com(fixo(p.excluido), lerItem)
	}
	// acesso (GRUPOS-01): só o id e a ação; nada da política, das redes ou do aparelho. Vale para a empresa toda, sem loja.
	for tipo, pares := range map[string]map[string][]string{
		AcessoPoliticaAlterada: {"politica": {"versao_publicada", "modo_alterado", "quatro_maos_alterado", "grupos_importados"}},
		AcessoGrupoAlterado:    {"grupo_acesso": {"modelo_instanciado", "modelo_atualizado", "tipo_negadas_alterados", "duas_etapas_exigida", "duas_etapas_dispensada", "contexto_alterado"}},
		AcessoRedeAlterada:     {"rede_conhecida": {"criada", "excluida"}},
		AcessoSessaoEncerrada:  {"sessao": {"sessao_encerrada", "sessoes_encerradas", "aparelho_bloqueado"}},
	} {
		for entidade, acoes := range pares {
			for _, acao := range acoes {
				m[entidade+":"+acao] = com(fixo(tipo), daEmpresa(acao))
			}
		}
	}
	return m
}()

// daEmpresa leva a ação na carga e tira a loja: o fato é da empresa toda.
func daEmpresa(acao string) func(context.Context, pgx.Tx, uuid.UUID) (map[string]any, error) {
	return func(context.Context, pgx.Tx, uuid.UUID) (map[string]any, error) {
		return map[string]any{"acao": acao, "loja_id": (*uuid.UUID)(nil)}, nil
	}
}

// DeAuditoria publica o evento correspondente a uma entrada da auditoria, se houver. dados é o JSON já serializado
// pela auditoria (pode ser vazio). Chamado por audit.Log.
func DeAuditoria(ctx context.Context, tx pgx.Tx, entidade string, id uuid.UUID, acao string, dados []byte) error {
	if semEventos(ctx) { // DEMO-01
		return nil
	}
	r, ok := deAuditoria[entidade+":"+acao]
	if !ok {
		return nil
	}
	carga := map[string]any{"id": id}
	if len(dados) > 0 && len(r.campos) > 0 {
		var d map[string]json.RawMessage
		if json.Unmarshal(dados, &d) == nil {
			for _, c := range r.campos {
				de, para, _ := strings.Cut(c, ":")
				if para == "" {
					para = de
				}
				if v, ok := d[de]; ok {
					carga[para] = v
				}
			}
		}
	}
	if r.ler != nil {
		extra, err := r.ler(ctx, tx, id)
		if err != nil {
			return err
		}
		for k, v := range extra {
			carga[k] = v
		}
	}
	tipo := r.tipo
	if r.porKey != "" {
		chave, _ := carga[r.porKey].(string)
		if tipo = r.tipos[chave]; tipo == "" {
			return nil // etapa desconhecida: sem evento a publicar
		}
	}
	if l, ok := carga["loja_id"]; ok && r.ler != nil {
		// loja do documento (e não a da sessão); nil = cadastro da empresa toda
		var loja *uuid.UUID
		switch v := l.(type) {
		case uuid.UUID:
			loja = &v
		case *uuid.UUID:
			loja = v
		}
		if loja == nil {
			delete(carga, "loja_id")
		}
		return PublicarNaLoja(ctx, tx, tipo, id, loja, carga)
	}
	return Publicar(ctx, tx, tipo, id, carga)
}

// Os leitores acrescentam à carga os campos de identificação do agregado (sem dados pessoais nem fiscais sensíveis):
// uma consulta por chave primária, só para eventos que serão publicados. Linha que sumiu não derruba a gravação.

func um(ctx context.Context, tx pgx.Tx, sql string, id uuid.UUID, destinos ...any) (bool, error) {
	err := tx.QueryRow(ctx, sql, id).Scan(destinos...)
	if err == pgx.ErrNoRows {
		return false, nil
	}
	return err == nil, err
}

func lerPedido(ctx context.Context, tx pgx.Tx, id uuid.UUID) (map[string]any, error) {
	var etapa, tipo, total string
	var cliente *uuid.UUID
	var loja uuid.UUID
	ok, err := um(ctx, tx, `SELECT etapa, tipo, cliente_id, total::text, loja_id FROM pedidos WHERE id = $1`, id, &etapa, &tipo, &cliente, &total, &loja)
	if !ok {
		return nil, err
	}
	return map[string]any{"etapa": etapa, "tipo": tipo, "cliente_id": cliente, "total": total, "loja_id": loja}, nil
}

func lerNotaFiscal(ctx context.Context, tx pgx.Tx, id uuid.UUID) (map[string]any, error) {
	var modelo, serie int
	var numero int64
	var status string
	var chave *string
	var pedido *uuid.UUID
	var loja uuid.UUID
	ok, err := um(ctx, tx, `SELECT modelo, serie, numero, status, chave, pedido_id, loja_id FROM notas_fiscais WHERE id = $1`, id, &modelo, &serie, &numero, &status, &chave, &pedido, &loja)
	if !ok {
		return nil, err
	}
	tipo := "nfe"
	if modelo == 65 {
		tipo = "nfce"
	}
	return map[string]any{"tipo": tipo, "serie": serie, "numero": numero, "status": status, "chave": chave, "pedido_id": pedido, "loja_id": loja}, nil
}

func lerNotaServico(ctx context.Context, tx pgx.Tx, id uuid.UUID) (map[string]any, error) {
	var serie int
	var numero int64
	var status string
	var pedido *uuid.UUID
	var loja uuid.UUID
	ok, err := um(ctx, tx, `SELECT serie, numero, status, pedido_id, loja_id FROM notas_servico WHERE id = $1`, id, &serie, &numero, &status, &pedido, &loja)
	if !ok {
		return nil, err
	}
	return map[string]any{"tipo": "nfse", "serie": serie, "numero": numero, "status": status, "pedido_id": pedido, "loja_id": loja}, nil
}

func lerNotaCompra(ctx context.Context, tx pgx.Tx, id uuid.UUID) (map[string]any, error) {
	var chave string
	var loja uuid.UUID
	ok, err := um(ctx, tx, `SELECT chave, loja_id FROM notas_compras WHERE id = $1`, id, &chave, &loja)
	if !ok {
		return nil, err
	}
	return map[string]any{"chave": chave, "loja_id": loja}, nil
}

func lerCompra(ctx context.Context, tx pgx.Tx, id uuid.UUID) (map[string]any, error) {
	var numero int64
	var total string
	var forn, loja uuid.UUID
	ok, err := um(ctx, tx, `SELECT numero, total::text, fornecedor_id, loja_id FROM compras WHERE id = $1`, id, &numero, &total, &forn, &loja)
	if !ok {
		return nil, err
	}
	return map[string]any{"numero": numero, "total": total, "fornecedor_id": forn, "loja_id": loja}, nil
}

func lerLancamento(ctx context.Context, tx pgx.Tx, id uuid.UUID) (map[string]any, error) {
	var numero int64
	var tipo, valor, venc string
	var pessoa *uuid.UUID
	var loja uuid.UUID
	ok, err := um(ctx, tx, `SELECT numero, tipo, valor::text, vencimento::text, pessoa_id, loja_id FROM lancamentos WHERE id = $1`, id, &numero, &tipo, &valor, &venc, &pessoa, &loja)
	if !ok {
		return nil, err
	}
	return map[string]any{"numero": numero, "tipo": tipo, "valor": valor, "vencimento": venc, "pessoa_id": pessoa, "loja_id": loja}, nil
}

// lojaDe lê só a loja do documento (o evento não fica na loja da sessão quando o usuário age em outra loja dele).
// A transferência fica na loja de origem.
func lojaDe(tabela, coluna string) func(context.Context, pgx.Tx, uuid.UUID) (map[string]any, error) {
	sql := `SELECT ` + coluna + ` FROM ` + tabela + ` WHERE id = $1`
	return func(ctx context.Context, tx pgx.Tx, id uuid.UUID) (map[string]any, error) {
		var loja uuid.UUID
		ok, err := um(ctx, tx, sql, id, &loja)
		if !ok {
			return nil, err
		}
		return map[string]any{"loja_id": loja}, nil
	}
}

// lojaPropria: o agregado é a própria loja (configuração fiscal da loja).
func lojaPropria(_ context.Context, _ pgx.Tx, id uuid.UUID) (map[string]any, error) {
	return map[string]any{"loja_id": id}, nil
}

func lerPessoa(ctx context.Context, tx pgx.Tx, id uuid.UUID) (map[string]any, error) {
	var papel, nome string
	var codigo int64
	ok, err := um(ctx, tx, `SELECT papel, codigo, nome FROM pessoas WHERE id = $1`, id, &papel, &codigo, &nome)
	if !ok {
		return nil, err
	}
	return map[string]any{"papel": papel, "codigo": codigo, "nome": nome, "loja_id": (*uuid.UUID)(nil)}, nil
}

func lerItem(ctx context.Context, tx pgx.Tx, id uuid.UUID) (map[string]any, error) {
	var tipo, codigo, nome string
	ok, err := um(ctx, tx, `SELECT tipo, codigo, nome FROM itens WHERE id = $1`, id, &tipo, &codigo, &nome)
	if !ok {
		return nil, err
	}
	return map[string]any{"tipo": tipo, "codigo": codigo, "nome": nome, "loja_id": (*uuid.UUID)(nil)}, nil
}

// ChavesDeAuditoria lista os pares "entidade:ação" que geram evento (para testes e documentação).
func ChavesDeAuditoria() []string {
	out := make([]string, 0, len(deAuditoria))
	for k := range deAuditoria {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
