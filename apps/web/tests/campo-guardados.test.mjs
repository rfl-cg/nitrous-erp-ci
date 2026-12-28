import assert from "node:assert/strict";
import test from "node:test";
import { carregar } from "./offline-ambiente.mjs";

// TEST-94: as regras dos pedidos guardados no aparelho do Modo vendedor sem sinal: quando um rascunho some, quando a lista avisa, o que o aparelho
// apaga ou corrige ao abrir, o resumo da fila e o corpo da contagem. O código é o de produção (`pages/campo/guardados-regras.ts`,
// `assinatura-regras.ts`, `fila-campo-regras.ts` e `contagem-regras.ts`; os módulos antigos reexportam): sem React, IndexedDB nem `session`.

const { validade, textoDias, resumirLista, rotuloEstado, destinoNoCarregar, totalDe, ehPronto, textoCopiaRascunho, filtrarRascunhos, porDia, pontosDe, precisaAssinarDeNovo, AVISO_DIAS, HISTORICO_DIAS, mesmaVersao, mesmoPedido, depoisDoEnvio, aceitaFalha } = await carregar("pages/campo/guardados-regras.ts");
const { hashDocumento } = await carregar("pages/campo/hash.ts");
const { VALIDADE_RASCUNHO_DIAS } = await carregar("pages/campo/carrinho-calculo.ts");
const { resumoFila, textoMudanca, checkinNaFila, semOCliente, paraConferirSemCliente, textoDescartarCliente, textoDescartarCheckin } = await carregar("pages/campo/fila-campo-regras.ts");
const { situacaoDoPrazo } = await carregar("pages/canais/privacidade-prazo.ts");
const { corpoDeEnvio, ehContagem, doContagem } = await carregar("pages/campo/contagem-regras.ts");

const DIA = 86_400_000;
const AGORA = Date.parse("2026-12-10T12:00:00Z");
const haDias = (n) => new Date(AGORA - n * DIA).toISOString();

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
const pagamento = (extra = {}) => ({ confirmado: true, forma_id: "f1", forma_nome: "PIX", quando: "avista", base: "2026-12-10", n: 2, intervalo: 30, entrada: false, ...extra });
/** Um rascunho pronto para enviar (cliente, uma linha e pagamento confirmado), mexido há `dias`. */
const rascunho = (extra = {}) => ({
  id: "r1",
  user_id: "u1",
  loja_id: "l1",
  criado_em: haDias(1),
  mexido_em: haDias(0),
  estado: "rascunho",
  linhas: [linha()],
  cliente: { id: "c1", nome: "Mercadinho" },
  pagamento: pagamento(),
  ...extra,
});
/** O mesmo rascunho com a assinatura do documento como está agora (vale enquanto ninguém mexer no pedido). */
const assinado = (r, extra = {}) => ({ ...r, assinatura: { imagem: "data:image/png;base64,AA", em: haDias(0), hash: hashDocumento(r), ...extra } });

test("as constantes: 30 dias de validade, aviso nos últimos 7, histórico de 30 dias", () => {
  assert.equal(VALIDADE_RASCUNHO_DIAS, 30);
  assert.equal(AVISO_DIAS, 7);
  assert.equal(HISTORICO_DIAS, 30);
});

test("validade: rascunho assinado nunca some sozinho, por mais velho que seja", () => {
  const v = validade(assinado(rascunho({ mexido_em: haDias(400) })), AGORA);
  assert.deepEqual(v, { assinado: true, dias: null, vencido: false, aviso: false });
});

test("validade: sem assinatura some depois de 30 dias sem ser mexido, com os dias contados para cima (ceil)", () => {
  assert.deepEqual(validade(rascunho({ mexido_em: haDias(0) }), AGORA), { assinado: false, dias: 30, vencido: false, aviso: false });
  assert.deepEqual(validade(rascunho({ mexido_em: haDias(10) }), AGORA), { assinado: false, dias: 20, vencido: false, aviso: false });
  // 10,5 dias parado: faltam 19,5, e o aviso diz 20 (nunca promete menos tempo do que resta)
  assert.equal(validade(rascunho({ mexido_em: haDias(10.5) }), AGORA).dias, 20);
  // no segundo exato do 30º dia vence; um instante antes ainda mostra «1 dia»
  assert.deepEqual(validade(rascunho({ mexido_em: haDias(30) }), AGORA), { assinado: false, dias: 0, vencido: true, aviso: true });
  const quaseVencido = validade(rascunho({ mexido_em: new Date(AGORA - 30 * DIA + 1000).toISOString() }), AGORA);
  assert.equal(quaseVencido.dias, 1);
  assert.equal(quaseVencido.vencido, false);
  // passou do prazo: dias negativos, vencido
  assert.deepEqual(validade(rascunho({ mexido_em: haDias(45) }), AGORA), { assinado: false, dias: -15, vencido: true, aviso: true });
});

test("validade: o aviso entra a partir de 7 dias restantes", () => {
  assert.equal(validade(rascunho({ mexido_em: haDias(22) }), AGORA).aviso, false, "faltam 8 dias");
  assert.equal(validade(rascunho({ mexido_em: haDias(22.5) }), AGORA).aviso, false, "faltam 7,5 -> 8 dias");
  const sete = validade(rascunho({ mexido_em: haDias(23) }), AGORA);
  assert.deepEqual([sete.dias, sete.aviso, sete.vencido], [7, true, false]);
  assert.equal(validade(rascunho({ mexido_em: haDias(29) }), AGORA).aviso, true);
});

test("validade: rascunho alterado depois de assinar perde a assinatura e o relógio volta a correr", () => {
  const base = rascunho({ mexido_em: haDias(40) });
  const velha = assinado(base);
  assert.equal(validade(velha, AGORA).assinado, true);
  // o vendedor mexeu no pedido (mais uma unidade): o hash da assinatura não bate mais
  const alterado = { ...velha, linhas: [linha({ quantidade: "2" })] };
  assert.deepEqual(validade(alterado, AGORA), { assinado: false, dias: -10, vencido: true, aviso: true });
});

test("textoDias: «1 dia» no singular (e para 0 ou menos), «N dias» nos demais", () => {
  assert.equal(textoDias(1), "1 dia");
  assert.equal(textoDias(0), "1 dia");
  assert.equal(textoDias(2), "2 dias");
  assert.equal(textoDias(30), "30 dias");
});

test("totalDe: linhas com desconto menos o desconto geral (valor ou percentual), nunca negativo", () => {
  const r = rascunho({ linhas: [linha({ quantidade: "2", valor_unit: "10,00" }), linha({ item_id: "i2", quantidade: "1", valor_unit: "5,50", desconto: "0,50", desconto_tipo: "valor" })] });
  assert.equal(totalDe(r), 25);
  assert.equal(totalDe({ ...r, desconto: "10", desconto_tipo: "percentual" }), 22.5);
  assert.equal(totalDe({ ...r, desconto: "5,00", desconto_tipo: "valor" }), 20);
  assert.equal(totalDe({ ...r, desconto: "99999", desconto_tipo: "valor" }), 0);
  assert.equal(totalDe({ linhas: [], desconto: "", desconto_tipo: "valor" }), 0);
});

test("ehPronto: só com cliente, produtos e pagamento confirmado", () => {
  assert.equal(ehPronto(rascunho()), true);
  assert.equal(ehPronto(rascunho({ cliente: undefined })), false);
  assert.equal(ehPronto(rascunho({ linhas: [] })), false);
  assert.equal(ehPronto(rascunho({ pagamento: undefined })), false);
  assert.equal(ehPronto(rascunho({ pagamento: pagamento({ confirmado: false }) })), false, "forma herdada do pedido anterior não vale");
});

test("resumirLista: prontos, total, assinados pendentes e o aviso «somem» com o menor número de dias", () => {
  const pronto1 = rascunho({ id: "a", estado: "pronto", mexido_em: haDias(1), linhas: [linha({ quantidade: "2" })] }); // 20
  const pronto2 = rascunho({ id: "b", estado: "pronto", mexido_em: haDias(25), linhas: [linha({ quantidade: "3" })] }); // 30; faltam 5
  const montando = rascunho({ id: "c", estado: "rascunho", mexido_em: haDias(27) }); // faltam 3
  const resumo = resumirLista([pronto1, pronto2, montando], AGORA);
  assert.deepEqual(resumo.prontos.map((r) => r.id), ["a", "b"]);
  assert.equal(resumo.totalProntos, 50);
  assert.equal(resumo.assinadosPendentes, 0);
  assert.deepEqual(resumo.somem, { n: 2, dias: 3 });
});

test("resumirLista: assinado conta como pendente e não entra no «somem»; vencido e «enviando»/«na_fila» também não", () => {
  const assinadoVelho = assinado(rascunho({ id: "a", estado: "pronto", mexido_em: haDias(29) }));
  const vencido = rascunho({ id: "b", estado: "rascunho", mexido_em: haDias(31) });
  const enviando = rascunho({ id: "c", estado: "enviando", mexido_em: haDias(29) });
  const naFila = rascunho({ id: "d", estado: "na_fila", mexido_em: haDias(29) });
  const resumo = resumirLista([assinadoVelho, vencido, enviando, naFila], AGORA);
  assert.equal(resumo.assinadosPendentes, 1);
  assert.equal(resumo.somem, null, "o assinado não some, o vencido já passou do aviso e os que estão subindo não contam");
  assert.deepEqual(resumo.prontos.map((r) => r.id), ["a"]);
  assert.deepEqual(resumirLista([], AGORA), { prontos: [], totalProntos: 0, assinadosPendentes: 0, somem: null });
});

test("rotuloEstado: um rótulo e um tom para cada estado", () => {
  assert.deepEqual(rotuloEstado(rascunho({ estado: "enviado" })), { texto: "No sistema", tom: "ok" });
  assert.deepEqual(rotuloEstado(rascunho({ estado: "enviando" })), { texto: "Enviando…", tom: "neutro" });
  assert.deepEqual(rotuloEstado(rascunho({ estado: "na_fila" })), { texto: "Na fila", tom: "aviso" });
  assert.deepEqual(rotuloEstado(rascunho({ estado: "precisa_revisao" })), { texto: "Pendente de conferência", tom: "erro" });
});

test("rotuloEstado: sem estado de envio, «Montado» até estar pronto; depois «Pronto», «Assinado» ou «Assinar novamente»", () => {
  assert.deepEqual(rotuloEstado(rascunho({ estado: "rascunho", pagamento: undefined })), { texto: "Montado", tom: "neutro" });
  assert.deepEqual(rotuloEstado(rascunho({ estado: "pronto" })), { texto: "Pronto", tom: "ok" });
  const ass = assinado(rascunho({ estado: "pronto" }));
  assert.deepEqual(rotuloEstado(ass), { texto: "Assinado", tom: "ok" });
  assert.deepEqual(rotuloEstado({ ...ass, linhas: [linha({ quantidade: "5" })] }), { texto: "Assinar novamente", tom: "aviso" });
  // ainda montando, mesmo com assinatura velha: «Montado» manda
  assert.deepEqual(rotuloEstado({ ...ass, pagamento: undefined, estado: "rascunho" }), { texto: "Montado", tom: "neutro" });
});

test("destinoNoCarregar: «enviado» fica no histórico por 30 dias e depois o aparelho apaga", () => {
  const enviado = (extra) => rascunho({ estado: "enviado", mexido_em: haDias(60), ...extra });
  assert.equal(destinoNoCarregar(enviado({ enviado_em: haDias(29) }), AGORA, false), "manter");
  assert.equal(destinoNoCarregar(enviado({ enviado_em: haDias(31) }), AGORA, false), "apagar");
  // no limite exato (30 dias) ainda fica: só depois de passar é que apaga
  assert.equal(destinoNoCarregar(enviado({ enviado_em: haDias(30) }), AGORA, false), "manter");
  // sem `enviado_em` conta a última mexida
  assert.equal(destinoNoCarregar(enviado({ enviado_em: undefined, mexido_em: haDias(31) }), AGORA, false), "apagar");
  assert.equal(destinoNoCarregar(enviado({ enviado_em: undefined, mexido_em: haDias(2) }), AGORA, false), "manter");
  // o «enviado» não depende de assinatura nem de validade do rascunho: só do histórico
  assert.equal(destinoNoCarregar(assinado(enviado({ enviado_em: haDias(31) })), AGORA, false), "apagar");
});

test("destinoNoCarregar: sem assinatura vencido é apagado; assinado, nunca; «enviando» e «na_fila» não", () => {
  for (const estado of ["rascunho", "pronto", "precisa_revisao"]) {
    assert.equal(destinoNoCarregar(rascunho({ estado, mexido_em: haDias(31) }), AGORA, false), "apagar", estado);
    assert.equal(destinoNoCarregar(rascunho({ estado, mexido_em: haDias(29) }), AGORA, false), "manter", estado);
    assert.equal(destinoNoCarregar(assinado(rascunho({ estado, mexido_em: haDias(300) })), AGORA, false), "manter", `${estado} assinado`);
  }
  // pedido que já está na fila do aparelho nunca é apagado por idade: ele ainda vai subir
  assert.equal(destinoNoCarregar(rascunho({ estado: "na_fila", mexido_em: haDias(300) }), AGORA, false), "manter");
  assert.equal(destinoNoCarregar(rascunho({ estado: "enviando", mexido_em: haDias(300) }), AGORA, true), "manter");
});

test("destinoNoCarregar: «enviando» sem envio em curso (o app fechou no meio) volta a «pronto»; com envio em curso fica", () => {
  assert.equal(destinoNoCarregar(rascunho({ estado: "enviando", mexido_em: haDias(1) }), AGORA, false), "voltar_a_pronto");
  assert.equal(destinoNoCarregar(rascunho({ estado: "enviando", mexido_em: haDias(1) }), AGORA, true), "manter");
  // «enviando» velho não é apagado: volta a «pronto» (o reenvio repete a mesma chave)
  assert.equal(destinoNoCarregar(rascunho({ estado: "enviando", mexido_em: haDias(90) }), AGORA, false), "voltar_a_pronto");
});

test("pontosDe: os campos que o sistema recusou, um por linha; sem campos, a mensagem", () => {
  assert.deepEqual(pontosDe({ tipo: "revisar", campos: { cliente: "Cliente bloqueado", linhas: "Sem estoque" }, mensagem: "Recusado" }), ["Cliente bloqueado", "Sem estoque"]);
  assert.deepEqual(pontosDe({ tipo: "revisar", campos: {}, mensagem: "Recusado" }), ["Recusado"]);
});

test("precisaAssinarDeNovo: só o enviado com pedido criado cuja assinatura o sistema recusou", () => {
  const base = assinado(rascunho({ estado: "enviado", pedido_id: "p1" }));
  assert.equal(precisaAssinarDeNovo({ ...base, assinatura: { ...base.assinatura, conflito: true } }), true);
  assert.equal(precisaAssinarDeNovo(base), false, "sem conflito");
  assert.equal(precisaAssinarDeNovo({ ...base, assinatura: { ...base.assinatura, conflito: true }, pedido_id: undefined }), false, "sem pedido criado");
  assert.equal(precisaAssinarDeNovo({ ...base, assinatura: { ...base.assinatura, conflito: true }, estado: "pronto" }), false, "ainda não enviado");
});

const item = (tipo, extra = {}) => ({ id: `${tipo}-${Math.random()}`, seq: 1, tipo, metodo: "POST", caminho: "/x", idempotency_key: "k", criado_em: haDias(0), tentativas: 0, proxima_em: 0, estado: "pendente", ...extra });

test("resumoFila: conta cada tipo; «decisões» só de cliente em revisão", () => {
  const itens = [
    item("pedido"),
    item("pedido", { estado: "revisao" }),
    item("cliente"),
    item("cliente", { estado: "revisao" }),
    item("cliente", { estado: "revisao" }),
    item("visita"),
    item("contagem"),
    item("contagem"),
    item("contagem"),
  ];
  assert.deepEqual(resumoFila(itens), { pedidos: 2, clientes: 3, visitas: 1, decisoes: 2, contagens: 3, total: 9 });
  assert.deepEqual(resumoFila([]), { pedidos: 0, clientes: 0, visitas: 0, decisoes: 0, contagens: 0, total: 0 });
  // pedido ou visita em revisão não é uma decisão de cadastro
  assert.equal(resumoFila([item("pedido", { estado: "revisao" }), item("visita", { estado: "revisao" })]).decisoes, 0);
});

test("textoMudanca: «preço alterado de X para Y» com o nome da linha e os valores em reais", () => {
  const t = textoMudanca({ item_id: "i1", variacao: "", nome: "Cabo USB", de: "10.00", para: "12.5", tabela_id: "t1" });
  assert.match(t, /^Cabo USB: preço alterado de R\$\s10,00 para R\$\s12,50\.$/);
});

const leitura = (extra = {}) => ({ contagem_id: "ct1", item_id: "i1", quantidade: "3", modo: "somar", chave: "k1", lida_em: "2026-12-10T10:00:00.000Z", _nome: "Cabo USB", _qtd_tela: "3 un", ...extra });

test("corpoDeEnvio da contagem: sem os campos só de tela e com a hora do envio no relógio do aparelho", () => {
  const corpo = corpoDeEnvio(leitura(), new Date("2026-12-10T11:30:00.000Z"));
  assert.deepEqual(corpo, { item_id: "i1", quantidade: "3", modo: "somar", chave: "k1", lida_em: "2026-12-10T10:00:00.000Z", enviado_em: "2026-12-10T11:30:00.000Z" });
  assert.ok(!("_nome" in corpo) && !("_qtd_tela" in corpo) && !("contagem_id" in corpo), "campos com `_` e a contagem (vai no caminho) não sobem");
  // sem a hora, usa o relógio de agora: a `lida_em` (hora do bip) nunca é trocada
  const agora = corpoDeEnvio(leitura({ modo: "substituir" }));
  assert.equal(agora.modo, "substituir");
  assert.equal(agora.lida_em, "2026-12-10T10:00:00.000Z");
  assert.ok(Math.abs(Date.now() - Date.parse(agora.enviado_em)) < 5000);
});

test("ehContagem e doContagem: separam os itens «contagem» da contagem pedida", () => {
  const a = item("contagem", { corpo: leitura({ contagem_id: "ct1" }) });
  const b = item("contagem", { corpo: leitura({ contagem_id: "ct2" }) });
  const c = item("pedido", { corpo: { contagem_id: "ct1" } });
  assert.equal(ehContagem(a), true);
  assert.equal(ehContagem(c), false);
  assert.deepEqual(doContagem([a, b, c], "ct1"), [a]);
  assert.deepEqual(doContagem([a, b, c], "ct2"), [b]);
  assert.deepEqual(doContagem([a, b, c], "nenhuma"), []);
});

test("cópia ao cliente de um rascunho: diz que não está confirmado, mostra o que ele paga e nunca custo, margem nem observação (campo-54)", () => {
  const r = {
    cliente: { nome: "Mercadinho" },
    linhas: [linha({ quantidade: "2", custo: "4.00", promo: { desconto: 4, origem: "Promoção Semana · 20%" } }), linha({ nome: "Café", variacao: "500 g" })],
    pagamento: { confirmado: true, forma_nome: "PIX", quando: "avista" },
    desconto: "1",
    desconto_tipo: "valor",
    observacoes: "margem apertada, não repetir",
  };
  const t = textoCopiaRascunho(r, "Loja Centro").replaceAll("\u00a0", " ");
  assert.equal(
    t,
    [
      "Rascunho de pedido, ainda não confirmado",
      "Loja Centro",
      "Cliente: Mercadinho",
      "",
      "Cabo USB: quantidade 2, preço R$ 10,00, total R$ 16,00 (de R$ 20,00) · Promoção Semana · 20%",
      "Café 500 g: quantidade 1, preço R$ 10,00, total R$ 10,00",
      "",
      "Desconto no pedido: R$ 1,00",
      "Total: R$ 25,00",
      "Pagamento: PIX · à vista (hoje)",
      "",
      "Valores e disponibilidade serão confirmados quando o pedido for registrado.",
    ].join("\n"),
  );
  assert.doesNotMatch(t, /custo|margem|4,00/i);
});

test("lista de rascunhos: busca pelo cliente sem acento, filtro por estado e grupo por dia (campo-54)", () => {
  const r = (id, nome, estado, mexido_em, extra = {}) => ({ id, cliente: nome ? { nome } : undefined, linhas: [linha()], estado, mexido_em, ...extra });
  const confirmado = { confirmado: true, forma_nome: "PIX", quando: "avista" };
  const rs = [
    r("1", "Padaria São José", "pronto", "2026-03-10T14:00:00", { pagamento: confirmado }),
    r("2", "Mercado Lima", "precisa_revisao", "2026-03-10T09:00:00", { pagamento: confirmado }),
    r("3", null, "rascunho", "2026-03-08T09:00:00"),
  ];
  const ids = (termo, filtro) => filtrarRascunhos(rs, termo, filtro).map((x) => x.id);
  assert.deepEqual(ids("", "todos"), ["1", "2", "3"]);
  assert.deepEqual(ids("sao jose", "todos"), ["1"]);
  assert.deepEqual(ids("", "prontos"), ["1"]);
  assert.deepEqual(ids("", "conferir"), ["2"]);
  assert.deepEqual(ids("", "faltando"), ["3"]);
  assert.deepEqual(ids("lima", "prontos"), []);
  assert.deepEqual(porDia(rs).map((g) => [g.dia, g.itens.length]), [["2026-03-10", 2], ["2026-03-08", 1]]);
});

// telas-56: o check-out só sobe depois do check-in da mesma visita; antes disso o servidor responde 404 e ele ficava preso.
test("checkinNaFila: acha o check-in da mesma visita, recusado ou esperando, e só o dela", () => {
  const checkout = { id: "o", tipo: "checkout", estado: "pendente", corpo: { visita_id: "v1" } };
  const recusado = { id: "i", tipo: "visita", estado: "revisao", corpo: { id: "v1" } };
  const outro = { id: "j", tipo: "visita", estado: "pendente", corpo: { id: "v2" } };
  assert.equal(checkinNaFila([outro, recusado, checkout], checkout), recusado);
  assert.equal(checkinNaFila([outro, checkout], checkout), undefined);
});

test("cadastro descartado: o pedido guardado fica, sem o cliente, para conferir e com a validade recomeçada", () => {
  const r = assinado(rascunho({ estado: "na_fila", mexido_em: haDias(45), cliente: { id: "tmp-1", nome: "Mercearia Nova" } }));
  const n = paraConferirSemCliente(r, haDias(0));
  assert.equal(n.cliente, undefined);
  assert.equal(n.estado, "precisa_revisao");
  assert.equal(n.linhas, r.linhas, "os itens ficam");
  assert.match(n.erros[0], /«Mercearia Nova» foi descartado\. Selecione o cliente/);
  // sem cliente a assinatura deixa de valer: com o relógio antigo o rascunho sumiria na abertura seguinte
  assert.equal(destinoNoCarregar(n, AGORA, false), "manter");
  assert.equal(semOCliente(r).estado, "na_fila", "o pedido em andamento só perde o cliente");
});

test("descartar: o texto diz o que acontece com os pedidos, o check-out, a fala e a execução", () => {
  assert.match(textoDescartarCliente("Bar", { guardados: 2, emAndamento: false }), /Os 2 pedidos salvos para este cliente NÃO são excluídos/);
  assert.match(textoDescartarCliente("Bar", { guardados: 1, emAndamento: true }), /O pedido salvo .*NÃO é excluído.* O pedido em andamento fica sem cliente/);
  assert.match(textoDescartarCliente("Bar", { guardados: 0, emAndamento: false }), /Nenhum pedido neste aparelho depende dele/);
  const t = textoDescartarCheckin("Bar", { checkout: true, fala: false, execucao: true });
  assert.match(t, /check-out desta visita está na fila e também é excluído/);
  assert.match(t, /execução no ponto de venda é mantida/);
  assert.doesNotMatch(t, /fala salva/);
});

test("pedido de dados do consumidor: o prazo em palavras", () => {
  const p = { prazo_em: "2026-12-25" };
  assert.deepEqual(situacaoDoPrazo(p, "2026-12-10"), { selo: "A entregar", tom: "wait", texto: "faltam 15 dias" });
  assert.equal(situacaoDoPrazo(p, "2026-12-24").texto, "falta 1 dia");
  assert.equal(situacaoDoPrazo(p, "2026-12-25").texto, "vence hoje");
  assert.deepEqual(situacaoDoPrazo(p, "2026-12-27"), { selo: "Atrasado", tom: "cancel", texto: "vencido há 2 dias" });
  assert.equal(situacaoDoPrazo({ ...p, entregue_em: "2026-12-12T10:00:00Z" }, "2026-12-27").selo, "Entregue");
});

test("pedido da fila: só a versão lida pode ser mandada ou regravada; o descartado não volta e o corrigido não é sobrescrito", () => {
  const lido = rascunho({ estado: "na_fila", mexido_em: haDias(1), cliente: { id: "c1", nome: "Bar" } });
  assert.equal(mesmaVersao({ ...lido }, lido), true);
  assert.equal(mesmaVersao({ ...lido, data_envio: "2026-12-10" }, lido), true, "o dia do envio é a própria fila que grava");
  for (const atual of [undefined, { ...lido, estado: "rascunho" }, { ...lido, mexido_em: haDias(0) }, { ...lido, observacoes: "outra" }, { ...lido, cliente: { id: "c2", nome: "Outro" } }])
    assert.equal(mesmaVersao(atual, lido), false);

  const enviado = { ...lido, estado: "enviado", numero: 7 };
  assert.deepEqual(depoisDoEnvio({ ...lido }, lido, enviado), { grava: enviado });
  const descartado = depoisDoEnvio(undefined, lido, enviado);
  assert.deepEqual([descartado.grava.estado, descartado.grava.numero], ["enviado", 7]);
  assert.match(descartado.grava.aviso_envio, /descartado ou alterado durante o envio: está no sistema como orçamento nº 7/);
  const corrigido = { ...lido, estado: "pronto", mexido_em: haDias(0), observacoes: "o que mudei" };
  const d = depoisDoEnvio(corrigido, lido, enviado);
  assert.deepEqual([d.grava.estado, d.grava.observacoes, d.grava.numero], ["pronto", "o que mudei", undefined], "o conteúdo novo fica");
  assert.match(d.grava.aviso, /orçamento nº 7/);
  assert.deepEqual(depoisDoEnvio({ ...corrigido, estado: "enviado" }, lido, enviado), { grava: null }, "a correção já subiu: não se mexe");
});

test("lote: o «pronto» que espera a vez só sai se nada mudou; depois de mandado, o estado não conta para gravar o resultado", () => {
  const lido = rascunho({ estado: "pronto", mexido_em: haDias(1), cliente: { id: "c1", nome: "Bar" } });
  assert.equal(mesmaVersao({ ...lido }, lido), true);
  assert.equal(mesmaVersao({ ...lido, estado: "na_fila" }, lido), false, "foi para a fila enquanto esperava");
  assert.equal(mesmaVersao(undefined, lido), false, "descartado");
  // outra aba abre a lista com o envio no ar e devolve «enviando» a «pronto»: é o mesmo pedido
  const enviando = { ...lido, estado: "enviando" };
  assert.equal(mesmoPedido({ ...enviando, estado: "pronto" }, enviando), true);
  const enviado = { ...enviando, estado: "enviado", numero: 3 };
  assert.deepEqual(depoisDoEnvio({ ...enviando, estado: "pronto" }, enviando, enviado), { grava: enviado });
});

test("falha de um envio atrasado: não volta por cima de «No sistema» nem de «Na fila»", () => {
  const lido = rascunho({ estado: "enviando", mexido_em: haDias(1) });
  for (const estado of ["enviando", "pronto", "precisa_revisao"]) assert.equal(aceitaFalha({ ...lido, estado }, lido), true, estado);
  for (const estado of ["enviado", "na_fila"]) assert.equal(aceitaFalha({ ...lido, estado }, lido), false, estado);
  assert.equal(aceitaFalha(undefined, lido), false, "descartado");
  assert.equal(aceitaFalha({ ...lido, mexido_em: haDias(0) }, lido), false, "corrigido");
});
