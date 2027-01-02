import assert from "node:assert/strict";
import test from "node:test";
import { carregar } from "./offline-ambiente.mjs";

// TEST-90: as contas do pedido do vendedor em campo (total com desconto, parcelas, o que falta, pontos para conferir e o
// `PedidoInput` que sobe para a API). Errar um centavo ou uma parcela é pedido com valor errado. O código é o de produção
// (`pages/campo/passos.ts` e `pages/vendas/blocos-calculo.ts`), sem mudança: só o `carregar` do TEST-89 resolve os imports.

const { totalComDesconto, descontoTotalPct, parcelasDe, maxParcelas, pendencia, feitos, pontosParaConferir, montarPedidoInput, novoPagamento, favoritas, prazoTexto, pagamentoCurto } = await carregar("pages/campo/passos.ts");
const { sub, cronograma } = await carregar("pages/vendas/blocos-calculo.ts");

const HOJE = "2026-12-10";
const centavos = (parcelas) => parcelas.reduce((t, p) => t + Math.round(Number(p.valor.replace(",", ".")) * 100), 0);

/** Uma linha do pedido como o vendedor a monta (valores em pt-BR, como o resto do estado). */
const linha = (extra = {}) => ({
  item_id: "i1",
  tipo: "produto",
  nome: "Cabo USB",
  codigo: "C1",
  unidade: "un",
  variacao: "",
  variacoes: [],
  precos: [{ tabela_id: "t1", valor: "10.00", padrao: true }],
  estoque: "100",
  detalhes: "",
  quantidade: "1",
  tabela_id: "t1",
  valor_unit: "10,00",
  desconto: "",
  desconto_tipo: "valor",
  ...extra,
});
const pag = (extra = {}) => ({ ...novoPagamento(HOJE), confirmado: true, forma_id: "f1", forma_nome: "PIX", ...extra });
const rascunho = (extra = {}) => ({ id: "r1", linhas: [linha()], cliente: { id: "c1", nome: "Mercadinho" }, pagamento: pag(), ...extra });

test("sub: bruto da linha menos o desconto (valor ou percentual), nunca negativo, arredondado em centavos", () => {
  assert.equal(sub(linha({ quantidade: "3", valor_unit: "10,00" })), 30);
  assert.equal(sub(linha({ quantidade: "3", valor_unit: "10,00", desconto: "5,00", desconto_tipo: "valor" })), 25);
  assert.equal(sub(linha({ quantidade: "3", valor_unit: "10,00", desconto: "10", desconto_tipo: "percentual" })), 27);
  assert.equal(sub(linha({ quantidade: "1", valor_unit: "10,00", desconto: "50,00" })), 0, "desconto maior que a linha: zero, não negativo");
  assert.equal(sub(linha({ quantidade: "3", valor_unit: "9,99", desconto: "33,3", desconto_tipo: "percentual" })), 19.99);
  assert.equal(sub(linha({ quantidade: "", valor_unit: "" })), 0);
  assert.equal(sub(linha({ quantidade: "1.234,5", valor_unit: "2,00" })), 2469, "vírgula e ponto de milhar pt-BR");
});

test("totalComDesconto: percentual, valor, maior que o total, zero, vazio e vírgula pt-BR", () => {
  assert.equal(totalComDesconto(200, "10"), 180);
  assert.equal(totalComDesconto(200, "10", "percentual"), 180);
  assert.equal(totalComDesconto(200, "15", "valor"), 185);
  assert.equal(totalComDesconto(200, "250", "valor"), 0, "desconto maior que o total não deixa negativo");
  assert.equal(totalComDesconto(200, "150", "percentual"), 0);
  assert.equal(totalComDesconto(200, "0"), 200);
  assert.equal(totalComDesconto(200, ""), 200);
  assert.equal(totalComDesconto(200), 200);
  assert.equal(totalComDesconto(200, "abc"), 200, "texto que não é número não desconta");
  assert.equal(totalComDesconto(100, "12,5", "percentual"), 87.5);
  assert.equal(totalComDesconto(100, "1.000,50", "valor"), 0);
  assert.equal(totalComDesconto(99.99, "10", "percentual"), 89.99, "centavos: 10% de 99,99 = 10,00 (arredondado) e sobra 89,99");
  assert.equal(totalComDesconto(0, "10"), 0);
  assert.equal(totalComDesconto(0.1, "5"), 0.09, "o desconto percentual é arredondado em centavos antes de subtrair (0,005 → 0,01)");
});

test("descontoTotalPct: soma o desconto das linhas e o geral sobre o bruto", () => {
  const ls = [linha({ quantidade: "2", valor_unit: "50,00" })]; // bruto 100
  assert.equal(descontoTotalPct(ls), 0);
  assert.equal(descontoTotalPct(ls, "10", "percentual"), 10);
  assert.equal(descontoTotalPct(ls, "20", "valor"), 20);
  assert.equal(descontoTotalPct([linha({ quantidade: "2", valor_unit: "50,00", desconto: "10", desconto_tipo: "valor" })], "10", "percentual"), 19, "linha 100-10=90, geral 10% → 81: 19% sobre o bruto");
  assert.equal(descontoTotalPct([linha({ quantidade: "0", valor_unit: "50,00" })], "10"), 0, "sem bruto não divide por zero");
  assert.equal(descontoTotalPct([], "10"), 0);
});

test("cronograma: n parcelas somando exatamente o total, diferença de centavos na última", () => {
  for (const [total, n] of [[100, 3], [100, 7], [0.1, 2], [1000.01, 12], [99.99, 5], [10, 48]]) {
    const ps = cronograma(total, n, 30, HOJE, "f1");
    assert.equal(ps.length, n);
    assert.equal(centavos(ps), Math.round(total * 100), `${total} em ${n}x soma o total`);
  }
  const p3 = cronograma(100, 3, 30, "2026-12-10", "f1");
  assert.deepEqual(p3.map((p) => p.valor), ["33,33", "33,33", "33,34"]);
  assert.deepEqual(p3.map((p) => p.vencimento), ["2026-12-10", "2027-01-10", "2027-02-10"], "30 em 30 dias cai no mesmo dia do mês");
  assert.deepEqual(cronograma(100, 7, 30, HOJE, "f1").map((p) => p.valor), ["14,28", "14,28", "14,28", "14,28", "14,28", "14,28", "14,32"], "a parcela é truncada (14,2857 → 14,28) e a última leva a diferença");
  assert.deepEqual(cronograma(100, 3, 10, "2026-12-10", "f1").map((p) => p.vencimento), ["2026-12-10", "2026-12-20", "2026-12-30"], "outros intervalos somam dias");
  assert.equal(cronograma(100, 1, 30, HOJE, "f1").length, 2, "mínimo 2 parcelas");
  assert.equal(cronograma(100, 99, 30, HOJE, "f1").length, 48, "máximo 48 parcelas");
  assert.equal(cronograma(100, 2, 30, HOJE, "f9")[0].forma_id, "f9");
});

test("parcelasDe: à vista, 15 e 30 dias, outra data", () => {
  assert.deepEqual(parcelasDe(pag({ quando: "avista" }), 180, HOJE), [{ vencimento: HOJE, valor: "180,00", forma_id: "f1" }]);
  assert.equal(parcelasDe(pag({ quando: "dias15" }), 180, HOJE)[0].vencimento, "2026-12-25");
  assert.equal(parcelasDe(pag({ quando: "dias30" }), 180, HOJE)[0].vencimento, "2027-01-09");
  assert.equal(parcelasDe(pag({ quando: "outra", data: "2027-03-01" }), 180, HOJE)[0].vencimento, "2027-03-01");
  assert.equal(parcelasDe(pag({ quando: "outra", data: undefined }), 180, HOJE)[0].vencimento, HOJE, "outra sem data cai na base");
  assert.equal(parcelasDe(pag({ quando: "dias15" }), 1234.5, HOJE)[0].valor, "1.234,50", "valor em pt-BR com milhar");
});

test("parcelasDe: vencimento nunca no passado", () => {
  const velho = "2026-12-01"; // o pagamento foi confirmado há 9 dias
  assert.equal(parcelasDe(pag({ quando: "avista", base: velho }), 50, HOJE)[0].vencimento, HOJE);
  assert.equal(parcelasDe(pag({ quando: "dias15", base: velho }), 50, HOJE)[0].vencimento, "2026-12-16", "base + 15 já é futuro: fica como está");
  assert.equal(parcelasDe(pag({ quando: "outra", data: "2026-11-30" }), 50, HOJE)[0].vencimento, HOJE);
  const ps = parcelasDe(pag({ quando: "parcelado", n: 3, intervalo: 30, entrada: true, base: velho }), 90, HOJE);
  assert.equal(ps[0].vencimento, HOJE, "entrada antiga vai para hoje");
  assert.ok(ps.every((p) => p.vencimento >= HOJE));
});

test("parcelasDe: parcelado 2, 3 e 12x somam exatamente o total, com ou sem entrada", () => {
  for (const total of [100, 100.01, 99.99, 1000, 0.05, 333.33]) {
    for (const n of [2, 3, 12]) {
      for (const entrada of [false, true]) {
        const ps = parcelasDe(pag({ quando: "parcelado", n, intervalo: 30, entrada }), total, HOJE);
        assert.equal(ps.length, n);
        assert.equal(centavos(ps), Math.round(total * 100), `${total} em ${n}x (entrada: ${entrada})`);
        assert.ok(ps.every((p) => p.forma_id === "f1"));
      }
    }
  }
  const sem = parcelasDe(pag({ quando: "parcelado", n: 3, intervalo: 30 }), 100, HOJE);
  assert.deepEqual(sem.map((p) => p.vencimento), ["2027-01-09", "2027-02-09", "2027-03-09"], "sem entrada: a 1ª vence daqui a um intervalo");
  const com = parcelasDe(pag({ quando: "parcelado", n: 3, intervalo: 30, entrada: true }), 100, HOJE);
  assert.deepEqual(com.map((p) => p.vencimento), [HOJE, "2027-01-10", "2027-02-10"], "com entrada: a 1ª vence hoje");
  assert.deepEqual(com.map((p) => p.valor), ["33,33", "33,33", "33,34"]);
  assert.equal(parcelasDe(pag({ quando: "parcelado", n: 2, intervalo: 0 }), 10, HOJE)[0].vencimento, "2027-01-09", "intervalo 0 vale 30 (mesmo padrão do formulário)");
});

test("maxParcelas: parcelamento só no boleto e no cartão de crédito (CEL-05)", () => {
  assert.equal(maxParcelas({ tipo: "cartao_debito" }), 1);
  assert.equal(maxParcelas({ tipo: "cartao_credito" }), 12);
  assert.equal(maxParcelas({ tipo: "boleto" }), 12);
  assert.equal(maxParcelas({ tipo: "pix" }), 1);
  assert.equal(maxParcelas(undefined), 12);
});

test("pendencia e feitos: a ordem dos passos é cliente, produtos, pagamento, revisar", () => {
  assert.equal(pendencia(null).chave, "cliente");
  assert.equal(pendencia(null).texto, "selecionar o cliente");
  assert.deepEqual(feitos(null), [false, false, false, false]);
  const cliente = { id: "c1", nome: "M" };
  assert.deepEqual(pendencia({ cliente, linhas: [], pagamento: undefined }), { passo: 2, chave: "produtos", texto: "selecionar os produtos" });
  // produtos sem cliente: o cliente continua sendo o primeiro que falta
  assert.equal(pendencia({ cliente: undefined, linhas: [linha()], pagamento: undefined }).chave, "cliente");
  assert.deepEqual(pendencia({ cliente, linhas: [linha()], pagamento: undefined }), { passo: 3, chave: "pagamento", texto: "selecionar o pagamento" });
  // pagamento herdado do pedido anterior (não confirmado) não vale
  assert.equal(pendencia({ cliente, linhas: [linha()], pagamento: pag({ confirmado: false }) }).chave, "pagamento");
  assert.deepEqual(pendencia({ cliente, linhas: [linha()], pagamento: pag() }), { passo: 4, chave: "revisar", texto: "revisar o pedido" });
  assert.deepEqual(feitos({ cliente, linhas: [linha()], pagamento: pag() }), [true, true, true, false], "revisar nunca está feito");
});

test("pontosParaConferir: estoque, preço abaixo da tabela, desconto acima do teto e o caso sem ponto", () => {
  const ctx = { descontoMaxPct: 10, total: 100 };
  const chaves = (r, c = ctx) => pontosParaConferir(r, c).map((p) => p.chave);

  assert.deepEqual(pontosParaConferir({ linhas: [linha()], desconto: "", desconto_tipo: "percentual" }, ctx), [], "pedido em ordem: nenhum ponto");

  const est = pontosParaConferir({ linhas: [linha({ quantidade: "5", estoque: "3" })] }, ctx);
  assert.equal(est.length, 1);
  assert.equal(est[0].chave, "estoque:i1");
  assert.equal(est[0].texto, "5 un pedidas, 3 em estoque.");
  assert.equal(pontosParaConferir({ linhas: [linha({ quantidade: "1", estoque: "0", unidade: "cx" })] }, ctx)[0].texto, "1 cx pedida, 0 em estoque.", "singular");
  assert.deepEqual(chaves({ linhas: [linha({ quantidade: "3", estoque: "3" })] }), [], "estoque igual à quantidade não avisa");
  assert.deepEqual(chaves({ linhas: [linha({ tipo: "servico", quantidade: "9", estoque: "0" })] }), [], "serviço não tem estoque");
  assert.equal(pontosParaConferir({ linhas: [linha({ quantidade: "2", estoque: "1", variacao: "Azul" })] }, ctx)[0].forte, "Cabo USB Azul:");

  const preco = pontosParaConferir({ linhas: [linha({ valor_unit: "9,00" })] }, ctx);
  assert.deepEqual(preco.map((p) => p.chave), ["preco:i1"]);
  assert.match(preco[0].texto, /abaixo da tabela/);
  assert.deepEqual(chaves({ linhas: [linha({ valor_unit: "10,00" })] }), [], "no preço da tabela: sem ponto");
  assert.deepEqual(chaves({ linhas: [linha({ valor_unit: "12,00" })] }), [], "acima da tabela: sem ponto");
  assert.deepEqual(chaves({ linhas: [linha({ valor_unit: "9,997" })] }), [], "tolerância de meio centavo");
  assert.deepEqual(chaves({ linhas: [linha({ precos: [] })] }), [], "sem preço de tabela não compara");

  const desc = pontosParaConferir({ linhas: [linha({ quantidade: "10", valor_unit: "10,00" })], desconto: "15", desconto_tipo: "percentual" }, ctx);
  assert.deepEqual(desc.map((p) => p.chave), ["desconto"]);
  assert.equal(desc[0].forte, "Desconto de 15,00%");
  assert.match(desc[0].texto, /teto do seu perfil \(10,00%\)/);
  assert.deepEqual(chaves({ linhas: [linha({ quantidade: "10", valor_unit: "10,00" })], desconto: "10", desconto_tipo: "percentual" }), [], "no teto: sem ponto");
  assert.deepEqual(chaves({ linhas: [linha({ quantidade: "10", valor_unit: "10,00" })], desconto: "50", desconto_tipo: "percentual" }, { descontoMaxPct: null, total: 50 }), [], "sem teto no perfil: sem ponto");
  assert.deepEqual(chaves({ linhas: [linha({ quantidade: "10", valor_unit: "10,00", desconto: "20", desconto_tipo: "percentual" })] }), ["desconto"], "desconto da linha também conta");

  assert.deepEqual(chaves({ linhas: [linha()] }, { ...ctx, credito: { situacao: "atrasado" } }), ["credito:atraso"]);
  assert.deepEqual(chaves({ linhas: [linha()] }, { ...ctx, total: 300, credito: { limite: "500", emUso: "300" } }), ["credito"], "limite 500, em uso 300: sobram 200 para um pedido de 300");
  assert.deepEqual(chaves({ linhas: [linha()] }, { ...ctx, total: 100, credito: { limite: "500", emUso: "300" } }), [], "cabe no limite");
  assert.deepEqual(chaves({ linhas: [linha()] }, { ...ctx, total: 100, credito: { limite: "0" } }), [], "limite 0 = sem limite cadastrado");
  assert.deepEqual(chaves({ linhas: [linha()] }, { ...ctx, total: 100, credito: { zeroVale: true } }), ["credito"], "limite zero que vale: não cabe nenhum pedido");
  const hoje = pontosParaConferir({ linhas: [linha()] }, { ...ctx, pedidosHoje: { n: 2, total: 50 } });
  assert.deepEqual(hoje.map((p) => p.chave), ["hoje"]);
  assert.match(hoje[0].texto, /já tem 2 pedidos hoje/);
  assert.deepEqual(chaves({ linhas: [linha()] }, { ...ctx, pedidosHoje: { n: 0, total: 0 } }), []);
});

test("montarPedidoInput: condição sem, avista e parcelado; parcelas somam o total já com desconto", () => {
  const ls = [linha({ item_id: "a", quantidade: "3", valor_unit: "33,33" }), linha({ item_id: "b", quantidade: "1", valor_unit: "0,01", desconto: "50", desconto_tipo: "percentual" })];
  const bruto = sub(ls[0]) + sub(ls[1]);
  assert.equal(bruto, 100, "99,99 + 0,01 (50% de 0,01 = 0,005 arredonda para 0,01)");

  const sem = montarPedidoInput(rascunho({ linhas: ls, pagamento: undefined }), HOJE);
  assert.equal(sem.condicao, "sem");
  assert.deepEqual(sem.parcelas, []);
  assert.equal(sem.cliente_id, "c1");
  assert.equal(sem.data, HOJE);

  const avista = montarPedidoInput(rascunho({ linhas: ls, desconto: "10", desconto_tipo: "percentual", pagamento: pag({ quando: "avista" }) }), HOJE);
  assert.equal(avista.condicao, "avista");
  assert.equal(avista.parcelas.length, 1);
  assert.deepEqual(avista.parcelas[0], { vencimento: HOJE, valor: "90", forma_id: "f1", observacao: "" }, "100 − 10% = 90: a parcela é o total já com o desconto geral");

  for (const n of [2, 3, 12]) {
    const par = montarPedidoInput(rascunho({ linhas: ls, desconto: "7,5", desconto_tipo: "percentual", pagamento: pag({ quando: "parcelado", n, intervalo: 30 }) }), HOJE);
    assert.equal(par.condicao, "parcelado");
    assert.equal(par.parcelas.length, n);
    const total = totalComDesconto(bruto, "7,5", "percentual");
    assert.equal(par.parcelas.reduce((t, p) => t + Math.round(Number(p.valor) * 100), 0), Math.round(total * 100), `${n}x soma o total com desconto`);
    assert.ok(par.parcelas.every((p) => p.vencimento >= HOJE && p.forma_id === "f1" && p.observacao === ""));
  }
});

test("montarPedidoInput: desconto_tipo padrão, itens em formato da API e código do gerente só quando há", () => {
  const base = montarPedidoInput(rascunho({ linhas: [linha({ item_id: "a", quantidade: "2,5", valor_unit: "10,50", desconto: "1,00", tabela_id: "t1" })], desconto: undefined, desconto_tipo: undefined, observacoes: undefined }), HOJE);
  assert.equal(base.desconto_tipo, "percentual", "sem tipo, o desconto geral é percentual");
  assert.equal(base.desconto, "", "sem desconto: vazio");
  assert.equal(base.observacoes, "");
  assert.equal(base.codigo_gerente, undefined);
  assert.deepEqual(base.itens, [{ item_id: "a", quantidade: "2.5", tabela_id: "t1", valor_unit: "10.5", desconto: "1", desconto_tipo: "valor" }], "números no formato da API (ponto decimal)");
  assert.equal(montarPedidoInput(rascunho({ linhas: [linha({ tabela_id: "" })] }), HOJE).itens[0].tabela_id, undefined, "tabela vazia não vai");

  assert.equal(montarPedidoInput(rascunho(), HOJE, "G-123").codigo_gerente, "G-123");
  assert.equal(montarPedidoInput(rascunho(), HOJE, "").codigo_gerente, undefined);

  const v = montarPedidoInput(rascunho({ desconto: "12,5", desconto_tipo: "valor", observacoes: "Entregar de manhã" }), HOJE);
  assert.equal(v.desconto, "12.5");
  assert.equal(v.desconto_tipo, "valor");
  assert.equal(v.observacoes, "Entregar de manhã");
});

test("montarPedidoInput: desconto em valor maior que o pedido zera o total e as parcelas", () => {
  const r = montarPedidoInput(rascunho({ linhas: [linha({ quantidade: "1", valor_unit: "10,00" })], desconto: "999", desconto_tipo: "valor", pagamento: pag({ quando: "avista" }) }), HOJE);
  assert.equal(r.parcelas[0].valor, "0");
});

test("prazoTexto e favoritas: as frases e a ordem que o vendedor lê", () => {
  assert.equal(prazoTexto(pag({ quando: "avista" })), "à vista (hoje)");
  assert.equal(prazoTexto(pag({ quando: "dias15" })), "em 15 dias");
  assert.equal(prazoTexto(pag({ quando: "outra", data: "2027-03-01" })), "em 1 de março");
  assert.equal(prazoTexto(pag({ quando: "outra", data: undefined })), "em outra data");
  assert.equal(prazoTexto(pag({ quando: "parcelado", n: 3, intervalo: 30 })), "3x de 30 em 30 dias");

  const formas = [
    { id: "a", nome: "Cartão", tipo: "cartao_credito" },
    { id: "b", nome: "Boleto", tipo: "boleto" },
    { id: "c", nome: "PIX", tipo: "pix" },
    { id: "d", nome: "Dinheiro", tipo: "dinheiro" },
  ];
  assert.deepEqual(favoritas(formas, {}).map((f) => f.id), ["c", "b", "d"], "sem uso: PIX, boleto, dinheiro");
  assert.deepEqual(favoritas(formas, { a: 5, d: 1 }).map((f) => f.id), ["a", "d", "c"], "mais usadas primeiro; no empate vale a preferência");
  assert.deepEqual(favoritas(formas, {}, 1).map((f) => f.id), ["c"]);
});

test("condição curta do cartão da lista (campo-54)", () => {
  const p = { confirmado: true, forma_nome: "Boleto", quando: "parcelado", n: 2, intervalo: 15 };
  assert.equal(pagamentoCurto(p), "Boleto 2x/15d");
  assert.equal(pagamentoCurto({ ...p, forma_nome: "PIX", quando: "avista" }), "PIX à vista");
  assert.equal(pagamentoCurto({ ...p, quando: "dias30" }), "Boleto em 30 dias");
  assert.equal(pagamentoCurto({ ...p, confirmado: false }), "sem pagamento");
  assert.equal(pagamentoCurto(undefined), "sem pagamento");
});

const { totalDoPedido, baseDoCupom, descontoDoCupom } = await carregar("pages/campo/passos.ts");
const { semLotesDesatualizados } = await carregar("pages/campo/carrinho-calculo.ts");

const comCupom = (extra = {}) => {
  const r = rascunho({ cupom: "DEZ", ...extra });
  return { ...r, cupom_calculo: { base: baseDoCupom(r), desconto: 1.5 } };
};

test("total do pedido: cupom sai antes do desconto geral e o frete entra por último", () => {
  const r = comCupom({ linhas: [linha({ quantidade: "10" })], desconto: "10", desconto_tipo: "percentual", frete: "20,00" });
  assert.equal(descontoDoCupom(r), 1.5);
  assert.equal(totalDoPedido(r), 108.65, "100 - 1,50 = 98,50; menos 10% = 88,65; mais 20");
  assert.equal(totalDoPedido(rascunho()), 10, "sem cupom e sem frete, o total de antes");
  assert.equal(totalDoPedido(rascunho({ frete: "" })), 10);
});

test("cupom: o desconto calculado só vale para o mesmo cupom, cliente e itens", () => {
  const r = comCupom();
  assert.equal(descontoDoCupom(r), 1.5);
  assert.equal(descontoDoCupom({ ...r, linhas: [linha({ quantidade: "2" })] }), 0);
  assert.equal(descontoDoCupom({ ...r, cliente: { id: "c2", nome: "Outro" } }), 0);
  assert.equal(descontoDoCupom({ ...r, cupom: "OUTRO" }), 0);
  assert.equal(descontoDoCupom({ ...r, cupom: undefined }), 0);
});

test("envio: cupom, frete, observação interna e lote só quando preenchidos", () => {
  const antigo = montarPedidoInput(rascunho(), HOJE);
  for (const campo of ["frete", "cupom_codigo", "observacoes_internas"]) assert.equal(campo in antigo, false, `${campo} não vai num rascunho sem ele`);
  assert.equal("lotes" in antigo.itens[0], false);
  const novo = montarPedidoInput(comCupom({ frete: "12,50", observacoes_internas: "Entregar pelos fundos", linhas: [linha({ lotes: [{ lote_id: "lt1", numero: "A1", quantidade: "1" }] })] }), HOJE);
  assert.equal(novo.frete, "12.5");
  assert.equal(novo.cupom_codigo, "DEZ");
  assert.equal(novo.observacoes_internas, "Entregar pelos fundos");
  assert.equal(novo.itens[0].lotes[0].lote_id, "lt1");
  const semNada = montarPedidoInput(rascunho({ frete: "0,00", observacoes_internas: "   " }), HOJE);
  assert.equal("frete" in semNada, false);
  assert.equal("observacoes_internas" in semNada, false);
});

test("lote escolhido cai quando a quantidade deixa de ser a soma dos lotes", () => {
  const lotes = [{ lote_id: "lt1", numero: "A1", quantidade: "2" }, { lote_id: "lt2", numero: "B2", quantidade: "1" }];
  assert.equal(semLotesDesatualizados([linha({ quantidade: "3", lotes })])[0].lotes, lotes);
  assert.equal(semLotesDesatualizados([linha({ quantidade: "4", lotes })])[0].lotes, undefined);
  assert.equal(semLotesDesatualizados([linha({ quantidade: "3" })])[0].lotes, undefined);
});
