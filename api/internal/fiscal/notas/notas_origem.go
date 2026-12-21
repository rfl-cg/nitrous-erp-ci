package notas

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/ibge"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// naturezaPadrao percorre os tipos na ordem indicada, priorizando a loja dentro de cada tipo.
func naturezaPadrao(ctx context.Context, tx pgx.Tx, loja uuid.UUID, padroes ...string) (uuid.UUID, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT n.id
 FROM unnest($2::text[]) WITH ORDINALITY AS tipo(padrao, ordem)
 CROSS JOIN fiscal_naturezas n
 LEFT JOIN fiscal_naturezas_padroes_loja p
   ON p.tenant_id = n.tenant_id AND p.natureza_id = n.id AND p.loja_id = $1 AND p.padrao = tipo.padrao
 WHERE $1 = ANY(n.lojas) AND NOT n.somente_homologacao
   AND (p.padrao IS NOT NULL OR n.padrao = tipo.padrao)
 ORDER BY tipo.ordem, p.padrao IS NULL
 LIMIT 1`, loja, padroes).Scan(&id)
	if err == pgx.ErrNoRows {
		return uuid.Nil, apperr.InvalidMsg("Cadastre uma natureza de operação disponível nesta loja e marque-a como padrão em Fiscal › Opções auxiliares › Naturezas de operações.")
	}
	return id, err
}

// ratear divide um valor em centavos proporcionalmente às bases (o resto vai para as maiores frações).
// Não troca por num.RatearAcumulado: a regra é outra (maiores frações, não acumulado) e os goldens fiscais dependem dela. Ex.: 0,10 entre
// três bases iguais dá 0,04/0,03/0,03 aqui e 0,03/0,04/0,03 por acumulado (PENDENCIAS.md, OE-22).
func ratear(total decimal.Decimal, bases []decimal.Decimal) []decimal.Decimal {
	out := make([]decimal.Decimal, len(bases))
	soma := decimal.Zero
	for _, b := range bases {
		soma = soma.Add(b)
	}
	if !total.IsPositive() || !soma.IsPositive() {
		return out
	}
	type resto struct {
		i int
		r decimal.Decimal
	}
	var restos []resto
	dado := decimal.Zero
	for i, b := range bases {
		exato := total.Mul(b).Div(soma)
		out[i] = exato.Truncate(2)
		dado = dado.Add(out[i])
		restos = append(restos, resto{i, exato.Sub(out[i])})
	}
	sort.SliceStable(restos, func(a, b int) bool { return restos[a].r.GreaterThan(restos[b].r) })
	centavo := decimal.New(1, -2)
	for k := 0; dado.LessThan(total) && k < len(restos); k++ {
		out[restos[k].i] = out[restos[k].i].Add(centavo)
		dado = dado.Add(centavo)
	}
	return out
}

// msgImportadoSemNota: a venda importada de planilha (V-02b) é só histórico; a nota dela, se existiu, saiu no sistema antigo.
const msgImportadoSemNota = "Esta venda foi importada de planilha: é só histórico e não gera nota fiscal."

// GerarDeVenda cria o rascunho da NF-e (55) ou da NFC-e (65) a partir de uma venda. Não transmite nada.
func (s *Service) GerarDeVenda(ctx context.Context, modelo int, pedidoID uuid.UUID) (NotaFiscal, error) {
	if err := modeloValido(modelo); err != nil {
		return NotaFiscal{}, err
	}
	if err := perms.Require(ctx, "fiscal.notas.criar"); err != nil {
		return NotaFiscal{}, err
	}
	if err := perms.Require(ctx, "vendas.vendas.ver"); err != nil {
		return NotaFiscal{}, err
	}
	var out NotaFiscal
	var in NotaInput
	var loja uuid.UUID
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var etapa string
		var clienteID *uuid.UUID
		var frete, tp, ts, total decimal.Decimal
		var numero *int64
		var entregaNaNFe, importado bool
		err := tx.QueryRow(ctx, `SELECT loja_id, etapa, cliente_id, frete, total_produtos, total_servicos, total, numero_venda, entrega_na_nfe, importado FROM pedidos WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, pedidoID).Scan(
			&loja, &etapa, &clienteID, &frete, &tp, &ts, &total, &numero, &entregaNaNFe, &importado)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Venda")
		}
		if err != nil {
			return err
		}
		if etapa != "venda" {
			return apperr.InvalidMsg("Só uma venda gera nota fiscal. Gere a venda a partir do orçamento primeiro.")
		}
		if importado {
			return apperr.InvalidMsg(msgImportadoSemNota)
		}
		var existente int64
		if err := tx.QueryRow(ctx, `SELECT n.numero FROM notas_fiscais n WHERE n.pedido_id = $1 AND n.modelo = $2 AND `+notaAtivaVendaSQL+` LIMIT 1`, pedidoID, modelo).Scan(&existente); err == nil {
			return apperr.Conflict(fmt.Sprintf("Esta venda já tem a %s nº %d.", nomeModelo(modelo), existente))
		} else if err != pgx.ErrNoRows {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT item_id, quantidade, valor_unit, subtotal FROM pedido_itens WHERE pedido_id = $1 AND tipo = 'produto' ORDER BY ordem`, pedidoID)
		if err != nil {
			return err
		}
		type linha struct {
			item         uuid.UUID
			qtd, vu, sub decimal.Decimal
		}
		var ls []linha
		for rows.Next() {
			var l linha
			if err := rows.Scan(&l.item, &l.qtd, &l.vu, &l.sub); err != nil {
				rows.Close()
				return err
			}
			ls = append(ls, l)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if len(ls) == 0 {
			return apperr.InvalidMsg("A venda não tem produtos. Serviços saem em NFS-e.")
		}
		// Desconto do pedido (sobre produtos e serviços) e frete entram nos itens, na proporção do valor.
		descPedido := tp.Add(ts).Add(frete).Sub(total)
		if descPedido.IsNegative() {
			descPedido = decimal.Zero
		}
		if ts.IsPositive() {
			descPedido = descPedido.Mul(tp).Div(tp.Add(ts)).Round(2)
		}
		bases := make([]decimal.Decimal, len(ls))
		for i, l := range ls {
			bases[i] = l.sub
		}
		descs, fretes := ratear(descPedido, bases), ratear(frete, bases)

		in = NotaInput{LojaID: &loja}
		for i, l := range ls {
			desc := r2(l.qtd.Mul(l.vu)).Sub(l.sub)
			if desc.IsNegative() {
				desc = decimal.Zero
			}
			desc = desc.Add(descs[i])
			item := l.item
			in.Itens = append(in.Itens, NotaItemInput{ItemID: &item, Quantidade: l.qtd.String(), ValorUnit: l.vu.String(), Desconto: num.S2(desc), Frete: num.S2(fretes[i])})
		}
		// A NFC-e identifica o cliente pelo CPF/CNPJ. Preserva órgão público sem documento para validar o modelo antes de emitir.
		if clienteID != nil {
			var documento string
			var orgaoPublico bool
			if err := tx.QueryRow(ctx, `SELECT coalesce(documento, ''), orgao_publico FROM pessoas WHERE id = $1`, *clienteID).Scan(&documento, &orgaoPublico); err != nil {
				return err
			}
			if modelo == NFe || documento != "" || orgaoPublico {
				in.Destinatario = &NotaDestinatario{PessoaID: clienteID}
			}
		}
		// CV-05: venda de marketplace é operação não presencial pela internet (indPres 2) com o intermediador do canal (indIntermed 1).
		if modelo == NFe {
			if err := aplicarCanalDeVenda(ctx, tx, pedidoID, &in); err != nil {
				return err
			}
		}
		// X-39b: opção do pedido; só NF-e (a NFC-e não tem o grupo entrega). Desligada, nada muda.
		if modelo == NFe && entregaNaNFe {
			if in.Entrega, err = localEntregaDoPedido(ctx, tx, pedidoID, clienteID); err != nil {
				return err
			}
		}
		if modelo == NFe {
			var contribuinte bool
			if clienteID != nil {
				// cliente que sumiu segue como não contribuinte, como antes; erro de banco volta (ROB-51)
				if _, err := db.Opcional(tx.QueryRow(ctx, `SELECT coalesce(tipo_contribuinte = 1, false) FROM pessoas WHERE id = $1`, *clienteID), &contribuinte); err != nil {
					return err
				}
			}
			padroes := []string{"venda", "venda_contribuinte"}
			if contribuinte {
				padroes = []string{"venda_contribuinte", "venda"}
			}
			if in.NaturezaID, err = naturezaPadrao(ctx, tx, loja, padroes...); err != nil {
				return err
			}
			if clienteID == nil {
				return apperr.Invalid(map[string]string{"destinatario": "A venda não tem cliente. A NF-e precisa do destinatário: informe o cliente na venda ou crie a nota à mão."})
			}
		} else {
			if in.NaturezaID, err = naturezaPadrao(ctx, tx, loja, "cupom_fiscal", "venda"); err != nil {
				return err
			}
			prow, err := tx.Query(ctx, `SELECT forma_id, sum(valor) FROM pedido_parcelas WHERE pedido_id = $1 AND forma_id IS NOT NULL GROUP BY forma_id ORDER BY min(numero)`, pedidoID)
			if err != nil {
				return err
			}
			for prow.Next() {
				var fid uuid.UUID
				var v decimal.Decimal
				if err := prow.Scan(&fid, &v); err != nil {
					prow.Close()
					return err
				}
				in.Pagamentos = append(in.Pagamentos, NotaPagamento{FormaID: &fid, Valor: num.S2(v)})
			}
			prow.Close()
			if err := prow.Err(); err != nil {
				return err
			}
		}
		return s.criarTx(ctx, tx, modelo, in, "venda", &pedidoID, nil, &out)
	})
	return out, err
}

// GerarDeTransferencia cria o rascunho da NF-e de transferência entre lojas (a loja de origem emite para a de destino).
func (s *Service) GerarDeTransferencia(ctx context.Context, transferenciaID uuid.UUID) (NotaFiscal, error) {
	if err := perms.Require(ctx, "fiscal.notas.criar"); err != nil {
		return NotaFiscal{}, err
	}
	if err := perms.Require(ctx, "estoque.transferencias.ver"); err != nil {
		return NotaFiscal{}, err
	}
	var out NotaFiscal
	var in NotaInput
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var origem, destino uuid.UUID
		var numero int64
		err := tx.QueryRow(ctx, `SELECT loja_origem_id, loja_destino_id, numero FROM transferencias WHERE id = $1 AND situacao <> 'cancelada' FOR UPDATE`, transferenciaID).Scan(&origem, &destino, &numero)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Transferência")
		}
		if err != nil {
			return err
		}
		var existente int64
		if err := tx.QueryRow(ctx, `SELECT numero FROM notas_fiscais WHERE transferencia_id = $1 AND deleted_at IS NULL AND status <> 'cancelada' AND contingencia_substituta_id IS NULL LIMIT 1`, transferenciaID).Scan(&existente); err == nil {
			return apperr.Conflict(fmt.Sprintf("Esta transferência já tem a NF-e nº %d.", existente))
		} else if err != pgx.ErrNoRows {
			return err
		}
		dest, err := lerConfig(ctx, tx, destino, false)
		if err != nil {
			return err
		}
		in = NotaInput{LojaID: &origem, ConsumidorFinal: new(bool), Destinatario: &NotaDestinatario{
			Documento: dest.CNPJ, Nome: dest.RazaoSocial, IE: dest.IE, IM: dest.IM, CEP: dest.CEP, Logradouro: dest.Logradouro, Numero: dest.Numero, Complemento: dest.Complemento,
			Bairro: dest.Bairro, Cidade: dest.Cidade, CodigoMunicipio: dest.CodigoMunicipio, UF: dest.UF, Telefone: dest.Telefone, Email: dest.Email, Pais: "Brasil"}}
		if in.Destinatario.Nome == "" {
			in.Destinatario.Nome = dest.LojaNome
		}
		if in.NaturezaID, err = naturezaPadrao(ctx, tx, origem, "transferencia"); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT item_id, quantidade, custo_unit FROM transferencia_itens WHERE transferencia_id = $1 ORDER BY ordem`, transferenciaID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item uuid.UUID
			var q, custo decimal.Decimal
			if err := rows.Scan(&item, &q, &custo); err != nil {
				return err
			}
			in.Itens = append(in.Itens, NotaItemInput{ItemID: &item, Quantidade: q.String(), ValorUnit: custo.String()})
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		return s.criarTx(ctx, tx, NFe, in, "transferencia", nil, &transferenciaID, &out)
	})
	return out, err
}

// aplicarCanalDeVenda marca a nota de uma venda importada de um canal (mkt_pedidos): atendimento «operação não presencial, pela
// Internet» (2) e, com o intermediador ligado à conta e a opção «informar intermediador» ativa (padrão), o indicador 1 e o
// intermediador do canal (grupo infIntermed: CNPJ do canal e o identificador do vendedor nele).
func aplicarCanalDeVenda(ctx context.Context, tx pgx.Tx, pedidoID uuid.UUID, in *NotaInput) error {
	var intermediador *uuid.UUID
	var informar bool
	err := tx.QueryRow(ctx, `SELECT c.intermediador_id, coalesce(c.config->>'informar_intermediador', 'true') <> 'false'
		FROM mkt_pedidos m JOIN mkt_contas c ON c.id = m.conta_id WHERE m.pedido_id = $1 LIMIT 1`, pedidoID).Scan(&intermediador, &informar)
	if err == pgx.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	dois := 2
	in.Presenca = &dois
	if intermediador != nil && informar {
		um := 1
		in.IndIntermed, in.IntermediadorID = &um, intermediador
	}
	return completarMunicipioDoComprador(ctx, tx, in)
}

// completarMunicipioDoComprador preenche o código IBGE do município do destinatário de uma venda de canal: o comprador do canal
// nunca traz o código, então ele sai da tabela do IBGE pela cidade e UF (IBGE-01). Sem casar (nome fora da tabela ou ambíguo), o
// código continua em branco: a nota avisa e a pessoa informa.
func completarMunicipioDoComprador(_ context.Context, _ pgx.Tx, in *NotaInput) error {
	if in.Destinatario == nil || in.Destinatario.CodigoMunicipio != "" {
		return nil
	}
	in.Destinatario.CodigoMunicipio = ibge.Preencher(in.Destinatario.UF, in.Destinatario.Cidade)
	return nil
}

// localEntregaDoPedido monta o local de entrega da NF-e (X-39b) a partir do endereço de entrega do pedido, com o documento, a IE e o nome
// do cliente do pedido. Usa o mesmo NotaLocal do X-39 (normalizarLocal valida e o motor serializa o grupo entrega; não há segundo montador).
// Regras do leiaute (NT 2026.007 v1.11, grupo entrega do XSD 4.00, tipo TLocal): CNPJ ou CPF obrigatório, xLgr, nro, xBairro, cMun, xMun e UF
// obrigatórios, IE opcional; o grupo só vale quando o local é diferente do destinatário. Endereço incompleto recusa com mensagem de ação.
func localEntregaDoPedido(ctx context.Context, tx pgx.Tx, pedidoID uuid.UUID, clienteID *uuid.UUID) (*NotaLocal, error) {
	var raw []byte
	if err := tx.QueryRow(ctx, `SELECT endereco_entrega FROM pedidos WHERE id = $1`, pedidoID).Scan(&raw); err != nil {
		return nil, err
	}
	var e struct {
		CEP, Logradouro, Numero, Complemento, Bairro, Cidade, UF string
	}
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &e); err != nil {
			return nil, err
		}
	}
	var faltam []string
	for _, c := range []struct{ nome, v string }{{"CEP", e.CEP}, {"logradouro", e.Logradouro}, {"número", e.Numero}, {"bairro", e.Bairro}, {"cidade", e.Cidade}, {"UF", e.UF}} {
		if strings.TrimSpace(c.v) == "" {
			faltam = append(faltam, c.nome)
		}
	}
	if len(faltam) > 0 {
		return nil, apperr.Invalid(map[string]string{"endereco_entrega": "A venda pede o local de entrega na NF-e, mas o endereço de entrega está incompleto (falta: " + strings.Join(faltam, ", ") + "). Complete o endereço na venda ou desligue «Informar o local de entrega na NF-e»."})
	}
	if clienteID == nil {
		return nil, apperr.Invalid(map[string]string{"destinatario": "A venda não tem cliente. A NF-e precisa do destinatário: informe o cliente na venda ou crie a nota à mão."})
	}
	var nome, razao, doc, ie string
	var contribuinte bool
	if err := tx.QueryRow(ctx, `SELECT nome, coalesce(razao_social, ''), coalesce(documento, ''), coalesce(ie, ''), coalesce(tipo_contribuinte = 1, false) FROM pessoas WHERE id = $1`, *clienteID).Scan(&nome, &razao, &doc, &ie, &contribuinte); err != nil {
		return nil, err
	}
	// A IE do cliente é a da UF do endereço dele: só vai no grupo entrega quando o cliente é contribuinte do ICMS e o local é na mesma UF.
	// Em outra UF ela não vale para aquele local (o CCC consulta a IE na UF do local); a IE é opcional no TLocal e fica vazia.
	ufCliente, err := cadastros.UFPrincipal(ctx, tx, *clienteID)
	if err != nil {
		return nil, err
	}
	if !contribuinte || !strings.EqualFold(strings.TrimSpace(ufCliente), strings.TrimSpace(e.UF)) {
		ie = ""
	}
	if !fiscal.DocumentoLocalValido(br.Doc(doc)) {
		return nil, apperr.Invalid(map[string]string{"endereco_entrega": "A venda pede o local de entrega na NF-e, que usa o CPF ou CNPJ do cliente, mas o cadastro do cliente não tem um documento válido. Corrija o cadastro ou desligue «Informar o local de entrega na NF-e»."})
	}
	if razao != "" {
		nome = razao
	}
	// o endereço do pedido pode ter sido gravado antes do teto (SEG-36): corta para o rascunho continuar editável
	lgr, nro, cpl, bairro, cidade := enderecoNoTeto(e.Logradouro, e.Numero, e.Complemento, e.Bairro, e.Cidade)
	return &NotaLocal{Documento: doc, Nome: nome, IE: ie, CEP: e.CEP, Logradouro: lgr, Numero: nro, Complemento: cpl, Bairro: bairro, Cidade: cidade, UF: e.UF}, nil
}
