import assert from "node:assert/strict";
import test from "node:test";
import { carregar } from "./offline-ambiente.mjs";

// TEST-91: as regras que o Modo vendedor decide no aparelho, sem sinal, e que o servidor decide quando há rede. Uma diferença entre as duas
// pontas vira visita contestada à toa ou produto mostrado ao cliente sem saldo. Os valores esperados NÃO saem do código testado: cada bloco
// cita a regra do servidor de onde vêm (Go, base `integracao/lote-37`) e as distâncias são montadas pelo caminho inverso (metros → graus).
//   - visita:   api/internal/rotas/visitas.go:192-220 (`avaliar`), rotas/geo.go:15-22 (`DistanciaM`), rotas/service.go:83 (raio 150 m, precisão 100 m)
//   - catálogo: api/internal/vendas/campo.go:129 e platform/busca/busca.go:129-156 (todas as palavras, `LIKE %p%`, sobre o índice do item), :136 (serviço fica),
//     :172 (página de 100), :175 (`completa`), :224-231 (`com_estoque`, grupos contados sem o filtro de grupo, «sem» = grupo nulo), :251 (grupos, «sem grupo» por último)
//   - cliente:  api/internal/cadastros/pessoas.go:519 (`busca.Todas("p.busca", …)`) sobre `buscaTexto` (:361: nome, razão social, documento cru e formatado, e-mail, telefone e celular em dígitos, código)
// ATENÇÃO — onde o aparelho ainda DIFERE do servidor (cada teste assim diz «regra do aparelho, difere do servidor»; os achados estão em `PENDENCIAS.md`, TEST-91):
//   - (a busca de cliente e a de catálogo foram igualadas ao servidor no ROB-93; só o e-mail do cliente fica fora: o `CampoCliente` do cache não o traz.)
//   - (o «sem grupo» offline e o «para o cliente» com `sem_saldo_ok`, e a precisão do GPS ausente, foram igualados ao servidor no UX-57; só o cache que ainda não tem o
//     `sem_saldo_ok` (antes da próxima sincronia completa, `ESQUEMA_CATALOGO`) esconde, sem saldo, o que não é serviço.)
// O código é o de produção (`pages/campo/*-calculo.ts`, `catalogo-filtro.ts`, `cliente-busca.ts`), sem mudança: o `carregar` do TEST-89 resolve os imports.

const { distanciaM, avaliar, sobrepor, linkNavegar, telefoneLink } = await carregar("pages/campo/rota-calculo.ts");
const { filtrarCatalogo, baseDoMeta, textoDe, emOrdem, ordemNome } = await carregar("pages/campo/catalogo-filtro.ts");
const { palavrasDe, trechos, MAX_PALAVRAS, MAX_TAMANHO_PALAVRA } = await carregar("pages/campo/busca.ts");
const { casaCliente, casaPalavras, textoDoCliente } = await carregar("pages/campo/cliente-busca.ts");
const { parado, precoPadrao, linhaDoItem, idadeH, VALIDADE_CARRINHO_H } = await carregar("pages/campo/carrinho-calculo.ts");

// ---------- visita: distância e raio ----------

const RAIO_TERRA_M = 6371000; // rotas/geo.go:15
const M_POR_GRAU = (RAIO_TERRA_M * Math.PI) / 180; // 1° de latitude, ≈ 111 195 m
const BASE = { lat: -12.9714, lng: -38.5014 }; // `pontoBase` de app/rotas_visita_test.go
/** Ponto `m` metros ao norte da base: monta a distância pelo caminho inverso, sem chamar `distanciaM`. */
const aoNorte = (m, p = BASE) => ({ lat: p.lat + m / M_POR_GRAU, lng: p.lng });
const CFG = { raio_padrao_m: 150, precisao_max_m: 100 }; // padrões do servidor (rotas/service.go:83)
const PARADA = { lat: BASE.lat, lng: BASE.lng, raio_m: 150 };
const pos = (m, precisao_m = 12) => ({ ...aoNorte(m), precisao_m });

test("distanciaM: as mesmas medidas do teste Go (mapas_test.go:19-30)", () => {
  assert.equal(distanciaM(BASE, BASE), 0);
  const d = distanciaM(BASE, { lat: BASE.lat + 0.001, lng: BASE.lng });
  assert.ok(d >= 110 && d <= 112.5, `0,001° de latitude ≈ 111 m: ${d}`);
  const grau = distanciaM({ lat: 0, lng: 0 }, { lat: 0, lng: 1 });
  assert.ok(grau >= 111000 && grau <= 111400, `1° no equador: ${grau}`);
});

test("distanciaM: é simétrica e acompanha a montagem em metros", () => {
  const a = BASE;
  const b = { lat: -12.9, lng: -38.45 };
  assert.equal(distanciaM(a, b), distanciaM(b, a));
  for (const m of [35, 150, 820, 5000]) assert.ok(Math.abs(distanciaM(BASE, aoNorte(m)) - m) < 0.01, `${m} m`);
});

test("avaliar: dentro do raio e GPS bom é normal, com a distância arredondada e o raio (rotas_visita_test.go:243-247)", () => {
  assert.deepEqual(avaliar(pos(35), PARADA, CFG), { status: "normal", motivo: "", distancia_m: 35, raio_m: 150 });
});

test("avaliar: fora do raio marca como contestada, nunca bloqueia (visitas.go:213 e :217; teste Go: 820 m)", () => {
  assert.deepEqual(avaliar(pos(820, 15), PARADA, CFG), { status: "contestada", motivo: "fora_do_raio", distancia_m: 820, raio_m: 150 });
});

test("avaliar: GPS impreciso, mesmo perto (visitas.go:211-212; teste Go: 180 m de precisão)", () => {
  assert.deepEqual(avaliar(pos(35, 180), PARADA, CFG), { status: "contestada", motivo: "gps_impreciso", distancia_m: 35, raio_m: 150 });
});

test("avaliar: a ordem dos motivos é a do servidor: sem GPS, sem âncora, impreciso, fora do raio", () => {
  // sem posição vence tudo, até a parada sem ponto (visitas.go:197-198 antes de :202-206)
  assert.deepEqual(avaliar(null, PARADA, CFG), { status: "contestada", motivo: "sem_gps", distancia_m: null, raio_m: 150 });
  assert.deepEqual(avaliar(null, null, CFG), { status: "contestada", motivo: "sem_gps", distancia_m: null, raio_m: 150 });
  // com posição e sem ponto do cliente: sem âncora, sem distância (visitas.go:202-206)
  assert.deepEqual(avaliar(pos(35), null, CFG), { status: "contestada", motivo: "sem_ancora", distancia_m: null, raio_m: 150 });
  assert.equal(avaliar(pos(35), { lat: null, lng: BASE.lng, raio_m: 150 }, CFG).motivo, "sem_ancora");
  assert.equal(avaliar(pos(35), { lat: BASE.lat, lng: null, raio_m: 150 }, CFG).motivo, "sem_ancora");
  // impreciso e longe ao mesmo tempo: o motivo é o impreciso (o `case` da precisão vem antes do raio, visitas.go:211-212 antes de :213), com a distância preenchida
  assert.deepEqual(avaliar(pos(820, 180), PARADA, CFG), { status: "contestada", motivo: "gps_impreciso", distancia_m: 820, raio_m: 150 });
});

test("avaliar: precisão ausente ou que não é número é GPS impreciso, como no servidor (visitas.go:211: `PrecisaoM == nil`) (UX-57)", () => {
  const esperado = { status: "contestada", motivo: "gps_impreciso", distancia_m: 35, raio_m: 150 };
  for (const precisao_m of [undefined, null, NaN, "12"]) assert.deepEqual(avaliar({ ...aoNorte(35), precisao_m }, PARADA, CFG), esperado, String(precisao_m));
  assert.deepEqual(avaliar({ ...aoNorte(35) }, PARADA, CFG), esperado, "sem a chave");
  // o 0 é uma precisão (perfeita), não ausência
  assert.equal(avaliar(pos(35, 0), PARADA, CFG).status, "normal");
  // sem posição ou sem âncora continuam antes da precisão (visitas.go:197-206)
  assert.equal(avaliar(null, PARADA, CFG).motivo, "sem_gps");
  assert.equal(avaliar({ ...aoNorte(35) }, null, CFG).motivo, "sem_ancora");
});

test("avaliar: o limite da precisão é «maior que» (visitas.go:211): 100 m vale, 100,1 m não", () => {
  assert.equal(avaliar(pos(35, 100), PARADA, CFG).status, "normal");
  assert.equal(avaliar(pos(35, 100.1), PARADA, CFG).motivo, "gps_impreciso");
  // a precisão máxima é a da empresa (teste Go: `precisao_max_m: 80`)
  assert.equal(avaliar(pos(35, 90), PARADA, { raio_padrao_m: 150, precisao_max_m: 80 }).motivo, "gps_impreciso");
  assert.equal(avaliar(pos(35, 80), PARADA, { raio_padrao_m: 150, precisao_max_m: 80 }).status, "normal");
});

test("avaliar: exatamente no raio é normal; a conta é feita na distância arredondada (visitas.go:208 e :213)", () => {
  assert.deepEqual(avaliar(pos(150), PARADA, CFG), { status: "normal", motivo: "", distancia_m: 150, raio_m: 150 });
  // 150,4 m arredonda para 150: ainda dentro
  assert.equal(avaliar(pos(150.4), PARADA, CFG).status, "normal");
  // 150,6 m arredonda para 151: fora, e a distância mostrada é a arredondada
  assert.deepEqual(avaliar(pos(150.6), PARADA, CFG), { status: "contestada", motivo: "fora_do_raio", distancia_m: 151, raio_m: 150 });
});

test("avaliar: o raio próprio da parada ganha do raio padrão da empresa (teste Go: 1000 m e 30 m)", () => {
  // zona rural: os mesmos 820 m passam a valer com o raio de 1000 m do cliente
  assert.deepEqual(avaliar(pos(820, 15), { ...PARADA, raio_m: 1000 }, CFG), { status: "normal", motivo: "", distancia_m: 820, raio_m: 1000 });
  // o raio da parada menor que o padrão também ganha
  assert.equal(avaliar(pos(100), { ...PARADA, raio_m: 50 }, CFG).motivo, "fora_do_raio");
  // sem raio na parada vale o padrão da empresa (30 m): 35 m fica fora (rotas_visita_test.go:276-278)
  const semRaio = { lat: BASE.lat, lng: BASE.lng };
  assert.deepEqual(avaliar(pos(35), semRaio, { raio_padrao_m: 30, precisao_max_m: 100 }), { status: "contestada", motivo: "fora_do_raio", distancia_m: 35, raio_m: 30 });
  assert.equal(avaliar(pos(35), semRaio, CFG).status, "normal");
});

// ---------- visita: a rota com o que ainda está só no aparelho ----------

const parada = (cliente_id, extra = {}) => ({ cliente_id, cliente_nome: `Cliente ${cliente_id}`, ...extra });
const dia = (data, paradas, visitas = []) => ({ data, paradas, visitas });
// 10/12 12:00 em Brasília; e 22:30 de 10/12 em Brasília, que já é 11/12 em UTC (o dia é o do fuso de Brasília, `diaISO`)
const MEIO_DIA = "2026-12-10T15:00:00Z";
const NOITE = "2026-12-11T01:30:00Z";
const feita = (id, cliente_id, extra = {}) => ({ id, cliente_id, checkin_em: MEIO_DIA, resultado: "pedido", ...extra });

test("sobrepor: a parada visitada no aparelho aparece «na fila», com o id e o resultado da visita pendente", () => {
  const [d] = sobrepor([dia("2026-12-10", [parada("c1"), parada("c2")])], [feita("v1", "c1", { avaliacao: { status: "normal", motivo: "" } })]);
  assert.equal(d.paradas[0].visita_id, "v1");
  assert.equal(d.paradas[0].visita_status, "normal");
  assert.equal(d.paradas[0].resultado, "pedido");
  assert.equal(d.paradas[0].naFila, true);
  assert.equal(d.paradas[1].visita_id, undefined, "a outra parada não mexe");
  assert.equal(d.paradas[1].naFila, undefined);
  assert.deepEqual(d.avulsas, []);
});

test("sobrepor: sem avaliação a visita pendente é contestada (nada verificado vale como normal, visitas.go:197-198)", () => {
  const [d] = sobrepor([dia("2026-12-10", [parada("c1")])], [feita("v1", "c1")]);
  assert.equal(d.paradas[0].visita_status, "contestada");
});

test("sobrepor: a visita que o servidor já tem ganha da pendente (a parada fica como veio)", () => {
  const doServidor = parada("c1", { visita_id: "srv", visita_status: "normal", resultado: "sem_pedido" });
  const [d] = sobrepor([dia("2026-12-10", [doServidor], [{ id: "srv" }])], [feita("v1", "c1")]);
  assert.deepEqual(d.paradas[0], doServidor);
  assert.equal(d.paradas[0].naFila, undefined);
  assert.deepEqual(d.avulsas, [], "cliente da rota nunca vira visita avulsa");
});

test("sobrepor: cliente fora da rota vira visita avulsa, com os padrões «Cliente» e «contestada»", () => {
  const [d] = sobrepor([dia("2026-12-10", [parada("c1")])], [feita("v9", "x9", { cliente_nome: "Mercearia Nova", avaliacao: { status: "contestada", motivo: "fora_do_raio" } }), feita("v8", "x8")]);
  assert.deepEqual(d.avulsas, [
    { id: "v9", cliente_id: "x9", cliente_nome: "Mercearia Nova", checkin_em: MEIO_DIA, resultado: "pedido", status: "contestada", motivo: "fora_do_raio" },
    { id: "v8", cliente_id: "x8", cliente_nome: "Cliente", checkin_em: MEIO_DIA, resultado: "pedido", status: "contestada", motivo: "" },
  ]);
  assert.equal(d.paradas[0].naFila, undefined);
});

test("sobrepor: a pendente que o servidor já gravou (mesmo id) não aparece de novo como avulsa", () => {
  const [d] = sobrepor([dia("2026-12-10", [], [{ id: "v9" }])], [feita("v9", "x9")]);
  assert.deepEqual(d.avulsas, []);
});

test("sobrepor: cada visita cai no dia dela, no fuso de Brasília", () => {
  const dias = [dia("2026-12-10", [parada("c1")]), dia("2026-12-11", [parada("c1")])];
  const [d10, d11] = sobrepor(dias, [feita("v1", "c1", { checkin_em: NOITE })]); // 22:30 de 10/12 em Brasília
  assert.equal(d10.paradas[0].visita_id, "v1");
  assert.equal(d11.paradas[0].visita_id, undefined, "em UTC já era 11/12, mas o dia da visita é o de Brasília");
});

test("sobrepor: sem pendentes devolve a rota como veio, com a lista de avulsas vazia", () => {
  const rota = [dia("2026-12-10", [parada("c1")])];
  const [d] = sobrepor(rota, []);
  assert.deepEqual(d.paradas, rota[0].paradas);
  assert.deepEqual(d.avulsas, []);
});

// ---------- links de mapa e telefone ----------

function comAparelho(ua, f, extra = {}) {
  const antes = Object.getOwnPropertyDescriptor(globalThis, "navigator");
  Object.defineProperty(globalThis, "navigator", { configurable: true, value: { userAgent: ua, platform: "", maxTouchPoints: 0, ...extra } });
  try {
    return f();
  } finally {
    if (antes) Object.defineProperty(globalThis, "navigator", antes);
    else delete globalThis.navigator;
  }
}
const DESTINO = { lat: -12.9714, lng: -38.5014, nome: "Padaria Pão Quente" };

test("linkNavegar: cada aparelho abre o seu app de mapas, com o nome do cliente codificado", () => {
  const nome = encodeURIComponent(DESTINO.nome);
  assert.equal(comAparelho("Mozilla/5.0 (Linux; Android 14)", () => linkNavegar(DESTINO)), `geo:-12.9714,-38.5014?q=-12.9714,-38.5014(${nome})`);
  assert.equal(comAparelho("Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X)", () => linkNavegar(DESTINO)), `https://maps.apple.com/?daddr=-12.9714,-38.5014&q=${nome}`);
  // iPad novo se apresenta como Mac, mas tem toque
  assert.match(comAparelho("Mozilla/5.0 (Macintosh)", () => linkNavegar(DESTINO), { platform: "MacIntel", maxTouchPoints: 5 }), /^https:\/\/maps\.apple\.com\//);
  assert.equal(comAparelho("Mozilla/5.0 (X11; Linux x86_64)", () => linkNavegar(DESTINO)), "https://www.openstreetmap.org/directions?to=-12.9714%2C-38.5014");
});

test("telefoneLink: fica só com dígitos e o «+» do código do país", () => {
  assert.equal(telefoneLink("(71) 99999-1234"), "tel:71999991234");
  assert.equal(telefoneLink("+55 71 3333-4444"), "tel:+557133334444");
});

// ---------- catálogo ----------

const BASE_CAT = { loja_id: "L1", visao_completa: true, sincronizado_em: "2026-12-10T10:00:00Z" };
const preco = (valor, padrao = true, tabela_id = "t1") => ({ tabela_id, valor, padrao });
let seq = 0;
const item = (nome, extra = {}) => ({
  id: `i${++seq}`,
  tipo: "produto",
  codigo: `C${seq}`,
  codigo_barras: "",
  nome,
  grupo_id: null,
  grupo_nome: "",
  unidade: "un",
  estoque: "10",
  precos: [preco("10.00")],
  variacoes: [],
  embalagens: [],
  ...extra,
});
const G_CABOS = { grupo_id: "g-cabos", grupo_nome: "Cabos" };
const G_ACESS = { grupo_id: "g-acess", grupo_nome: "Acessórios" };
const G_CARR = { grupo_id: "g-carr", grupo_nome: "Carregadores" };

// Fora de ordem de propósito: a lista local sai sempre em ordem de nome, como no servidor.
const cabo_usb = item("Cabo USB-C 1m", { ...G_CABOS, codigo: "CB1", codigo_barras: "7891000000011", estoque: "10", embalagens: [{ codigo_barras: "7891000000099" }] });
const cabo_hdmi = item("Cabo HDMI 2m", { ...G_CABOS, codigo: "CB2", codigo_barras: "7891000000028", estoque: "0" });
const carregador = item("Carregador Rápido", { ...G_CARR, codigo: "CR1", estoque: "5" });
const capa = item("Capa de Celular", { ...G_ACESS, codigo: "CP1", estoque: "3" });
const instalacao = item("Instalação de câmera", { tipo: "servico", codigo: "SV1", estoque: "0" });
const pelicula = item("Película de Vidro", { codigo: "PV1", estoque: "7" });
const TODOS = [pelicula, cabo_usb, instalacao, carregador, capa, cabo_hdmi];
const nomes = (r) => r.items.map((i) => i.nome);

test("filtrarCatalogo: sem filtro devolve tudo em ordem de nome, com total e a página padrão de 100", () => {
  const r = filtrarCatalogo(TODOS, {}, BASE_CAT);
  assert.deepEqual(nomes(r), ["Cabo HDMI 2m", "Cabo USB-C 1m", "Capa de Celular", "Carregador Rápido", "Instalação de câmera", "Película de Vidro"]);
  assert.equal(r.total, 6);
  assert.equal(r.page, 1);
  assert.equal(r.per_page, 100); // `NovaJanela(f.Page, f.PerPage, 100, 500)`, campo.go:172
  assert.equal(r.loja_id, "L1");
  assert.equal(r.sincronizado_em, BASE_CAT.sincronizado_em);
});

test("filtrarCatalogo: busca por todas as palavras, em qualquer ordem, sem acento e sem diferenciar maiúscula (campo.go:129 e busca.Palavra/Todas: `LIKE %p%` ligado por AND)", () => {
  assert.deepEqual(nomes(filtrarCatalogo(TODOS, { q: "cabo" }, BASE_CAT)), ["Cabo HDMI 2m", "Cabo USB-C 1m"]);
  assert.deepEqual(nomes(filtrarCatalogo(TODOS, { q: "usb cabo" }, BASE_CAT)), ["Cabo USB-C 1m"], "todas as palavras, em qualquer ordem");
  assert.deepEqual(nomes(filtrarCatalogo(TODOS, { q: "CABO hdmi" }, BASE_CAT)), ["Cabo HDMI 2m"]);
  assert.deepEqual(nomes(filtrarCatalogo(TODOS, { q: "pelicula" }, BASE_CAT)), ["Película de Vidro"], "sem acento");
  assert.deepEqual(nomes(filtrarCatalogo(TODOS, { q: "CÂMERA instalacao" }, BASE_CAT)), ["Instalação de câmera"]);
  assert.deepEqual(nomes(filtrarCatalogo(TODOS, { q: "cabo vidro" }, BASE_CAT)), [], "falta uma palavra: não casa");
  assert.deepEqual(nomes(filtrarCatalogo(TODOS, { q: "   " }, BASE_CAT)), nomes(filtrarCatalogo(TODOS, {}, BASE_CAT)), "só espaços não filtra");
});

test("filtrarCatalogo: acha pelo código e pelo código de barras (itens.go:607); a embalagem só pelo barras inteiro (`=`, lista.go:695) e o nome do grupo não acha (ROB-93)", () => {
  assert.deepEqual(nomes(filtrarCatalogo(TODOS, { q: "CR1" }, BASE_CAT)), ["Carregador Rápido"]);
  assert.deepEqual(nomes(filtrarCatalogo(TODOS, { q: "7891000000028" }, BASE_CAT)), ["Cabo HDMI 2m"]);
  // ROB-93: a embalagem é comparada com `=` (itens/lista.go:695), não entra no texto da busca (antes, por «contém», o parcial também achava)
  assert.deepEqual(nomes(filtrarCatalogo(TODOS, { q: "7891000000099" }, BASE_CAT)), ["Cabo USB-C 1m"], "o código inteiro da embalagem acha o produto");
  assert.deepEqual(nomes(filtrarCatalogo(TODOS, { q: " 7891000000099 " }, BASE_CAT)), ["Cabo USB-C 1m"], "espaços nas pontas não atrapalham");
  assert.deepEqual(nomes(filtrarCatalogo(TODOS, { q: "891000000099" }, BASE_CAT)), [], "pedaço só da embalagem não acha");
  // ROB-93: o índice de busca do item (itens.go:607) não tem o nome do grupo
  assert.deepEqual(nomes(filtrarCatalogo(TODOS, { q: "acessorios" }, BASE_CAT)), [], "nome do grupo não acha");
  assert.deepEqual(nomes(filtrarCatalogo(TODOS, { q: "capa acessorios" }, BASE_CAT)), [], "nem junto do nome");
});

test("filtrarCatalogo: o nome, o código e o barras das variações acham o item pai (itens.go:607; campo.go:129 olha as variações) (ROB-93)", () => {
  const camiseta = item("Camiseta", { codigo: "CM1", variacoes: [{ variacao: "Azul GG", codigo: "CM1-AZ-GG", embalagens: [{ codigo_barras: "7892000000555" }] }, { variacao: "Preta P", codigo: "CM1-PR-P", embalagens: [] }] });
  const todos = [camiseta, pelicula];
  assert.deepEqual(nomes(filtrarCatalogo(todos, { q: "CM1-AZ-GG" }, BASE_CAT)), ["Camiseta"], "código da variação");
  assert.deepEqual(nomes(filtrarCatalogo(todos, { q: "azul" }, BASE_CAT)), ["Camiseta"], "nome da variação");
  assert.deepEqual(nomes(filtrarCatalogo(todos, { q: "camiseta preta" }, BASE_CAT)), ["Camiseta"], "palavras do item e da variação juntas");
  assert.deepEqual(nomes(filtrarCatalogo(todos, { q: "camiseta verde" }, BASE_CAT)), [], "falta uma palavra");
  assert.deepEqual(nomes(filtrarCatalogo(todos, { q: "7892000000555" }, BASE_CAT)), ["Camiseta"], "barras inteiro da embalagem da variação (o servidor também busca a variação com `=`)");
  assert.deepEqual(nomes(filtrarCatalogo(todos, { q: "7892000" }, BASE_CAT)), [], "pedaço do barras da embalagem da variação");
});

test("filtrarCatalogo: com_estoque deixa só o que tem saldo (campo.go:226-228), inclusive sem o serviço (que não tem saldo)", () => {
  const r = filtrarCatalogo(TODOS, { com_estoque: true }, BASE_CAT);
  assert.deepEqual(nomes(r), ["Cabo USB-C 1m", "Capa de Celular", "Carregador Rápido", "Película de Vidro"]);
  assert.equal(r.total, 4);
});

test("filtrarCatalogo: «para o cliente» com visão completa esconde o produto sem saldo e mantém o serviço (campo.go:136)", () => {
  const r = filtrarCatalogo(TODOS, { para_cliente: true }, BASE_CAT);
  assert.ok(!nomes(r).includes("Cabo HDMI 2m"), "produto com saldo 0 nunca aparece ao cliente");
  assert.ok(nomes(r).includes("Instalação de câmera"), "serviço fica, mesmo sem saldo");
  assert.equal(r.total, 5);
  // sem a opção, quem tem a visão completa vê tudo
  assert.ok(nomes(filtrarCatalogo(TODOS, {}, BASE_CAT)).includes("Cabo HDMI 2m"));
});

test("filtrarCatalogo: «para o cliente» mantém o item `sem_saldo_ok` com saldo 0 e esconde o que não o traz (campo.go `semSaldoOKSQL`) (UX-57)", () => {
  const lista = [
    item("Taxa de entrega", { codigo: "TX1", estoque: "0", sem_saldo_ok: true }), // não movimenta estoque
    item("Brinde do grupo liberado", { ...G_CABOS, codigo: "BR1", estoque: "0", sem_saldo_ok: true }), // grupo «sem estoque»
    item("Película de Vidro", { codigo: "PV1", estoque: "0", sem_saldo_ok: false }), // o servidor já disse que não
    item("Capa sem sinal", { codigo: "CS1", estoque: "0" }), // cache antigo, sem o campo
    item("Serviço sem sinal", { tipo: "servico", codigo: "SV2", estoque: "0" }), // cache antigo: continua como hoje
    item("Capa com saldo", { codigo: "CS2", estoque: "3", sem_saldo_ok: false }),
    item("Serviço do servidor novo", { tipo: "servico", codigo: "SV3", estoque: "0", sem_saldo_ok: true }),
  ];
  const r = filtrarCatalogo(lista, { para_cliente: true }, BASE_CAT);
  assert.deepEqual(nomes(r), ["Brinde do grupo liberado", "Capa com saldo", "Serviço do servidor novo", "Serviço sem sinal", "Taxa de entrega"]);
  assert.equal(r.total, 5);
  // sem «para o cliente» (e sem a regra do vendedor) o aparelho do gestor continua vendo tudo
  assert.equal(filtrarCatalogo(lista, {}, BASE_CAT).total, 7);
  // com «sem estoque» pedido a conta é do saldo, não do sinal (campo.go:226-228)
  assert.deepEqual(nomes(filtrarCatalogo(lista, { para_cliente: true, com_estoque: true }, BASE_CAT)), ["Capa com saldo"]);
  // quem já é vendedor tem o cache filtrado pelo servidor: nada a filtrar de novo
  assert.equal(filtrarCatalogo(lista, { para_cliente: true }, { ...BASE_CAT, visao_completa: false }).total, 7);
});

test("filtrarCatalogo: interruptor de estoque da empresa DESLIGADO + «para o cliente»: o item sem saldo aparece, como no servidor (campo.go: `restrito = filtrar`) (UX-58)", () => {
  const lista = [
    item("Capa com saldo", { codigo: "UX1", estoque: "3", sem_saldo_ok: false }),
    item("Capa sem saldo", { codigo: "UX2", estoque: "0", sem_saldo_ok: false }), // antes do UX-58 sumia
  ];
  const desligado = { ...BASE_CAT, filtrar_estoque: false };
  assert.deepEqual(nomes(filtrarCatalogo(lista, { para_cliente: true }, desligado)), ["Capa com saldo", "Capa sem saldo"]);
  assert.equal(filtrarCatalogo(lista, { para_cliente: true }, desligado).filtrar_estoque, false);
  // o pedido explícito de «com estoque» continua sendo do saldo (campo.go: `estq > 0`), com ou sem o interruptor
  assert.deepEqual(nomes(filtrarCatalogo(lista, { para_cliente: true, com_estoque: true }, desligado)), ["Capa com saldo"]);
  // ligado, ou sem o campo na base (cache de antes): a regra do vendedor, como hoje
  for (const base of [{ ...BASE_CAT, filtrar_estoque: true }, BASE_CAT]) {
    const r = filtrarCatalogo(lista, { para_cliente: true }, base);
    assert.deepEqual(nomes(r), ["Capa com saldo"]);
    assert.equal(r.filtrar_estoque, true);
  }
});

test("baseDoMeta: leva o interruptor do meta; meta de antes, sem o campo, vale ligado (UX-58)", () => {
  const meta = { sincronizado_em: "2026-12-10T10:00:00Z", baixado_em: "2026-12-10T10:00:05Z", visao_completa: true };
  const lista = [item("Cabo sem saldo", { codigo: "UX3", estoque: "0", sem_saldo_ok: false })];
  const escopo = { loja_id: "L1" };
  const antigo = baseDoMeta(escopo, meta);
  assert.deepEqual({ ...antigo }, { loja_id: "L1", visao_completa: true, sincronizado_em: meta.sincronizado_em, filtrar_estoque: undefined });
  assert.equal(filtrarCatalogo(lista, { para_cliente: true }, antigo).total, 0, "sem o campo: regra do vendedor (comportamento de antes)");
  assert.equal(filtrarCatalogo(lista, { para_cliente: true }, baseDoMeta(escopo, { ...meta, filtrar_estoque: false })).total, 1);
  assert.equal(filtrarCatalogo(lista, { para_cliente: true }, baseDoMeta(escopo, { ...meta, filtrar_estoque: true })).total, 0);
});

test("filtrarCatalogo: «para o cliente» SEM visão completa não filtra de novo (o cache do vendedor já veio filtrado do servidor)", () => {
  const vendedor = { ...BASE_CAT, visao_completa: false };
  assert.equal(filtrarCatalogo(TODOS, { para_cliente: true }, vendedor).total, 6);
});

test("filtrarCatalogo: `visao_completa` da resposta é falsa com «para o cliente» ou «como vendedor» (campo.go:175)", () => {
  assert.equal(filtrarCatalogo(TODOS, {}, BASE_CAT).visao_completa, true);
  assert.equal(filtrarCatalogo(TODOS, { para_cliente: true }, BASE_CAT).visao_completa, false);
  assert.equal(filtrarCatalogo(TODOS, { como_vendedor: true }, BASE_CAT).visao_completa, false);
  assert.equal(filtrarCatalogo(TODOS, {}, { ...BASE_CAT, visao_completa: false }).visao_completa, false, "quem não tem a visão completa nunca ganha ela");
});

test("filtrarCatalogo: grupos em ordem de nome, com a contagem, e «sem grupo» por último, chamado «Sem grupo» como no servidor (campo.go:251 e :259) (UX-57)", () => {
  const r = filtrarCatalogo(TODOS, {}, BASE_CAT);
  assert.deepEqual(
    r.grupos.map((g) => [g.id, g.quantidade]),
    [["g-acess", 1], ["g-cabos", 2], ["g-carr", 1], [null, 2]],
  );
  assert.deepEqual(r.grupos.map((g) => g.nome), ["Acessórios", "Cabos", "Carregadores", "Sem grupo"]);
  // mesmo que um grupo comece com «T» (depois de «Sem grupo» na ordem alfabética), o «sem grupo» fica por último
  const so = filtrarCatalogo([item("Tomada", { grupo_id: "g-t", grupo_nome: "Tomadas" }), item("Sem dono")], {}, BASE_CAT);
  assert.deepEqual(so.grupos.map((g) => g.nome), ["Tomadas", "Sem grupo"]);
});

test("filtrarCatalogo: a contagem dos grupos respeita a busca e o saldo, mas não o grupo escolhido (gruposWhere, campo.go:224-231)", () => {
  const comSaldo = filtrarCatalogo(TODOS, { com_estoque: true }, BASE_CAT);
  assert.deepEqual(comSaldo.grupos.map((g) => [g.id, g.quantidade]), [["g-acess", 1], ["g-cabos", 1], ["g-carr", 1], [null, 1]]);
  const buscado = filtrarCatalogo(TODOS, { q: "cabo" }, BASE_CAT);
  assert.deepEqual(buscado.grupos.map((g) => [g.id, g.quantidade]), [["g-cabos", 2]]);
  const doGrupo = filtrarCatalogo(TODOS, { grupo_id: "g-cabos" }, BASE_CAT);
  assert.equal(doGrupo.total, 2);
  assert.equal(doGrupo.grupos.length, 4, "as abas dos grupos continuam todas na tela");
});

test("filtrarCatalogo: grupo escolhido e «sem» (itens sem grupo)", () => {
  assert.deepEqual(nomes(filtrarCatalogo(TODOS, { grupo_id: "g-cabos" }, BASE_CAT)), ["Cabo HDMI 2m", "Cabo USB-C 1m"]);
  assert.deepEqual(nomes(filtrarCatalogo(TODOS, { grupo_id: "sem" }, BASE_CAT)), ["Instalação de câmera", "Película de Vidro"]);
  assert.deepEqual(nomes(filtrarCatalogo(TODOS, { grupo_id: "g-inexistente" }, BASE_CAT)), []);
  // o grupo se combina com a busca e o saldo
  assert.deepEqual(nomes(filtrarCatalogo(TODOS, { grupo_id: "g-cabos", com_estoque: true }, BASE_CAT)), ["Cabo USB-C 1m"]);
});

test("filtrarCatalogo: página e total (o total é de tudo o que casou, não só da página)", () => {
  const ordem = nomes(filtrarCatalogo(TODOS, {}, BASE_CAT));
  const p1 = filtrarCatalogo(TODOS, { per_page: 4 }, BASE_CAT);
  const p2 = filtrarCatalogo(TODOS, { per_page: 4, page: 2 }, BASE_CAT);
  assert.deepEqual(nomes(p1), ordem.slice(0, 4));
  assert.deepEqual(nomes(p2), ordem.slice(4));
  assert.equal(p2.items.length, 2);
  assert.equal(p1.total, 6);
  assert.equal(p2.total, 6);
  assert.deepEqual([p2.page, p2.per_page], [2, 4]);
  assert.deepEqual(nomes(filtrarCatalogo(TODOS, { per_page: 4, page: 3 }, BASE_CAT)), [], "depois da última página: vazia, com o total");
});

test("emOrdem e ordemNome: ordem de nome do pt-BR (Á antes de B, sem diferenciar maiúscula), sem mexer na lista de entrada", () => {
  assert.ok(ordemNome("Água", "Bola") < 0);
  assert.ok(ordemNome("abacaxi", "Banana") < 0);
  assert.equal(ordemNome("Cabo", "cabo"), 0, "sensibilidade «base»: igual");
  const entrada = [item("Zebra"), item("Água"), item("bola")];
  const antes = entrada.map((i) => i.nome);
  assert.deepEqual(emOrdem(entrada).map((i) => i.nome), ["Água", "bola", "Zebra"]);
  assert.deepEqual(entrada.map((i) => i.nome), antes, "a lista original não muda");
  assert.equal(emOrdem(entrada), emOrdem(entrada), "feita uma vez por carga do catálogo");
});

test("textoDe (como o `buscaTexto` do servidor, itens.go:607): nome, código, código de barras e, de cada variação, nome e código, sem acento e em minúsculas; sem grupo nem embalagem (ROB-93)", () => {
  const i = item("Película Ágil", { codigo: "PV9", codigo_barras: "789", grupo_nome: "Acessórios", embalagens: [{ codigo_barras: "555" }, { codigo_barras: "666" }], variacoes: [{ variacao: "Fosca Ç", codigo: "PV9-F", embalagens: [] }] });
  assert.equal(textoDe(i), "pelicula agil pv9 789 fosca c pv9-f");
  assert.equal(textoDe(i), textoDe(i));
  assert.equal(textoDe(item("Sem embalagem", { embalagens: undefined, variacoes: undefined })).includes("undefined"), false);
});

test("filtrarCatalogo: o código de barras da própria variação acha o item pai, como `itens.codigo_barras` do alias `v` (lista.go:695; campo.go:129) (ROB-96)", () => {
  const camiseta = item("Camiseta", { codigo: "CM1", variacoes: [{ variacao: "Azul GG", codigo: "CM1-AZ", codigo_barras: "7893000000771", embalagens: [] }, { variacao: "Preta P", codigo: "CM1-PR", embalagens: [] }] });
  const todos = [camiseta, pelicula];
  assert.deepEqual(nomes(filtrarCatalogo(todos, { q: "7893000000771" }, BASE_CAT)), ["Camiseta"], "o barras inteiro da variação");
  assert.deepEqual(nomes(filtrarCatalogo(todos, { q: "camiseta 7893000000771" }, BASE_CAT)), ["Camiseta"], "junto do nome do item");
  assert.deepEqual(nomes(filtrarCatalogo(todos, { q: "7893000000772" }, BASE_CAT)), [], "outro barras não acha");
  assert.ok(textoDe(camiseta).includes("azul gg cm1-az 7893000000771 preta p cm1-pr"), "o barras entra logo depois do código de cada variação; sem barras não sobra espaço nem «undefined»");
});

test("filtrarCatalogo: o NCM e a marca (`busca_extra`) acham o item sem sinal, como o `buscaTexto` do pai (itens.go) (ROB-100)", () => {
  const cabo = item("Cabo USB", { codigo: "CB1", busca_extra: "73269090 Elgin" });
  const todos = [cabo, pelicula];
  assert.deepEqual(nomes(filtrarCatalogo(todos, { q: "73269090" }, BASE_CAT)), ["Cabo USB"], "o NCM");
  assert.deepEqual(nomes(filtrarCatalogo(todos, { q: "elgin" }, BASE_CAT)), ["Cabo USB"], "a marca");
  assert.deepEqual(nomes(filtrarCatalogo(todos, { q: "ELGIN cabo" }, BASE_CAT)), ["Cabo USB"], "caixa alta e junto do nome");
  assert.deepEqual(nomes(filtrarCatalogo(todos, { q: "73269091" }, BASE_CAT)), [], "outro NCM não acha");
  const acentuado = item("Capinha", { busca_extra: "39269090 Fábrica Ágil" });
  assert.deepEqual(nomes(filtrarCatalogo([acentuado, pelicula], { q: "fabrica agil" }, BASE_CAT)), ["Capinha"], "sem acento");
  // cache de antes do campo: sem `busca_extra` o item continua achado pelo resto e não aparece «undefined» no texto
  const antigo = item("Cabo antigo", { codigo: "CA1" });
  assert.deepEqual(nomes(filtrarCatalogo([antigo, pelicula], { q: "ca1" }, BASE_CAT)), ["Cabo antigo"]);
  assert.deepEqual(nomes(filtrarCatalogo([antigo, pelicula], { q: "73269090" }, BASE_CAT)), [], "o cache de antes não tem o NCM (a próxima sincronia completa o traz)");
  assert.equal(textoDe(antigo).includes("undefined"), false);
  assert.equal(textoDe(item("Com extra", { codigo: "X1", busca_extra: "1234 Marca" })).endsWith(" 1234 marca"), true, "o `busca_extra` entra no fim do texto");
});

test("palavrasDe: só as 8 primeiras palavras, cada uma com até 64 letras, como `busca.Termos` (busca.go:46) (ROB-96)", () => {
  assert.equal(MAX_PALAVRAS, 8);
  assert.equal(MAX_TAMANHO_PALAVRA, 64);
  assert.deepEqual(palavrasDe("a b c d e f g h i j"), ["a", "b", "c", "d", "e", "f", "g", "h"], "a 9ª em diante é ignorada");
  assert.deepEqual(palavrasDe("Ação " + "x".repeat(70)), ["acao", "x".repeat(64)], "a palavra de 70 letras vira as primeiras 64");
  assert.deepEqual(palavrasDe("x".repeat(64)), ["x".repeat(64)], "64 letras ficam inteiras");
  assert.deepEqual(palavrasDe("é".repeat(70)), ["e".repeat(64)], "conta letras, não bytes");
  assert.deepEqual(palavrasDe("   "), []);
});

test("filtrarCatalogo: a 9ª palavra da busca é ignorada e a de 70 letras casa com um texto que só tem as primeiras 64 (busca.Termos) (ROB-96)", () => {
  const longo = "y".repeat(64);
  const i = item("Item um dois tres quatro cinco seis sete oito", { codigo: longo });
  const todos = [i, pelicula];
  assert.deepEqual(nomes(filtrarCatalogo(todos, { q: "item um dois tres quatro cinco seis sete naoexiste" }, BASE_CAT)), [i.nome], "a 9ª («naoexiste») não conta");
  assert.deepEqual(nomes(filtrarCatalogo(todos, { q: "item um dois tres quatro cinco seis naoexiste sete" }, BASE_CAT)), [], "a 8ª ainda conta");
  assert.deepEqual(nomes(filtrarCatalogo(todos, { q: longo + "zzzzzz" }, BASE_CAT)), [i.nome], "70 letras casam pelas primeiras 64");
});

test("trechos: o destaque usa o mesmo corte da busca (ROB-96)", () => {
  assert.deepEqual(trechos("abc def", "abc def"), [{ t: "abc", achou: true }, { t: " ", achou: false }, { t: "def", achou: true }]);
  const nono = trechos("zzz oito", "a b c d e f g h zzz");
  assert.ok(nono.every((t) => !t.achou), "a 9ª palavra não destaca");
});

// ---------- pedido: o carrinho «parado» e a linha do item ----------

const HORA_MS = 3_600_000;
const aHorasAtras = (h) => new Date(Date.now() - h * HORA_MS).toISOString();

test("parado: o pedido volta como estava até 8 h; depois fica parado (L25 do LUXUS, `VALIDADE_CARRINHO_H`)", () => {
  assert.equal(VALIDADE_CARRINHO_H, 8);
  assert.equal(parado({ mexido_em: aHorasAtras(1) }), false);
  assert.equal(parado({ mexido_em: aHorasAtras(7.9) }), false);
  assert.equal(parado({ mexido_em: aHorasAtras(8.1) }), true);
  assert.equal(parado({ mexido_em: aHorasAtras(30) }), true);
  assert.equal(parado(null), false, "sem pedido não há o que parar");
});

test("parado e idadeH: no limite exato de 8 h o pedido ainda não parou (a regra é «mais de 8 h»)", (t) => {
  const agora = Date.parse("2026-12-10T20:00:00Z");
  t.mock.method(Date, "now", () => agora); // o relógio parado: `parado` lê `Date.now()`
  const r = { mexido_em: "2026-12-10T12:00:00Z" }; // exatamente 8 h antes
  assert.equal(idadeH(r), 8);
  assert.equal(parado(r), false, "8 h em ponto ainda vale");
  assert.equal(parado({ mexido_em: "2026-12-10T11:59:59.999Z" }), true, "1 ms a mais e parou");
  assert.equal(idadeH({ mexido_em: "2026-12-10T19:00:00Z" }), 1);
  assert.equal(idadeH({ mexido_em: "2026-12-10T19:00:00Z" }, agora + HORA_MS), 2, "o relógio pode ser dado");
});

test("precoPadrao: o da tabela marcada como padrão; sem nenhuma marcada, o da primeira", () => {
  assert.equal(precoPadrao({ precos: [preco("9.00", false, "t0"), preco("12.50", true, "t1")] }), "12.50");
  assert.equal(precoPadrao({ precos: [preco("9.00", false, "t0"), preco("12.50", false, "t1")] }), "9.00");
  assert.equal(precoPadrao({ precos: [] }), undefined);
});

test("linhaDoItem: o «+» rápido soma 1 na tabela padrão, com o preço no formato do formulário (n2)", () => {
  const i = item("Cabo USB-C 1m", { ...G_CABOS, precos: [preco("8.5", false, "t0"), preco("12.5", true, "t1")], estoque: "10" });
  const l = linhaDoItem(i);
  assert.deepEqual(
    { item_id: l.item_id, pai_id: l.pai_id, grupo_id: l.grupo_id, tipo: l.tipo, nome: l.nome, codigo: l.codigo, unidade: l.unidade, variacao: l.variacao, estoque: l.estoque },
    { item_id: i.id, pai_id: i.id, grupo_id: "g-cabos", tipo: "produto", nome: "Cabo USB-C 1m", codigo: i.codigo, unidade: "un", variacao: "", estoque: "10" },
  );
  assert.deepEqual({ quantidade: l.quantidade, tabela_id: l.tabela_id, valor_unit: l.valor_unit, desconto: l.desconto, desconto_tipo: l.desconto_tipo }, { quantidade: "1", tabela_id: "t1", valor_unit: "12,50", desconto: "", desconto_tipo: "valor" });
});

test("linhaDoItem: as escolhas da folha do produto (tabela, quantidade, preço) e a variação ganham do padrão", () => {
  const i = item("Camiseta", { precos: [preco("30.00", true, "t1"), preco("25.00", false, "t2")], variacoes: [{ codigo: "CM-P", estoque: "2", item_id: "v-p", variacao: "P" }] });
  const tabela = linhaDoItem(i, { tabela_id: "t2", quantidade: 3 });
  assert.deepEqual([tabela.tabela_id, tabela.valor_unit, tabela.quantidade], ["t2", "25,00", "3"]);
  assert.equal(linhaDoItem(i, { valor_unit: "19,90" }).valor_unit, "19,90", "o preço digitado vale");
  const variacao = { item_id: "v-p", codigo: "CM-P", variacao: "P", estoque: "2", precos: [preco("32.00", true, "t1")] };
  const v = linhaDoItem(i, { variacao });
  assert.deepEqual([v.item_id, v.pai_id, v.codigo, v.variacao, v.estoque, v.valor_unit], ["v-p", i.id, "CM-P", "P", "2", "32,00"]);
  assert.deepEqual(v.variacoes, [{ codigo: "CM-P", estoque: "2", item_id: "v-p", variacao: "P" }]);
  // tabela pedida que não existe: cai na padrão
  assert.equal(linhaDoItem(i, { tabela_id: "nao-existe" }).tabela_id, "t1");
  // item sem preço: linha em zero, sem quebrar
  const sem = linhaDoItem(item("Brinde", { precos: [] }));
  assert.deepEqual([sem.tabela_id, sem.valor_unit], ["", "0,00"]);
});

// ---------- busca de cliente ----------

const cliente = (extra = {}) => ({ id: "c1", nome: "Mercearia São Jorge", razaoSocial: "Jorge & Filhos Ltda", documento: "12345678000199", telefone: "(71) 99999-1234", cidade: "Salvador", ...extra });

test("textoDoCliente + casaPalavras (o texto pronto do cache) dão o mesmo que casaCliente", () => {
  const c = cliente({ codigo: 4821, fones: "7133334444 7199998888" });
  const texto = textoDoCliente(c);
  for (const t of ["mercearia jorge", "4821", "salvador", "345.678", "44447199", "98888"]) assert.equal(casaPalavras(texto, t.split(" ")), casaCliente(c, t), t);
});

test("casaCliente: termo vazio casa todo mundo", () => {
  assert.equal(casaCliente(cliente(), ""), true);
  assert.equal(casaCliente(cliente(), "   "), true);
});

test("casaCliente: o termo só de dígitos é uma palavra contida no `buscaTexto` (pessoas.go:361/:519): documento, telefones, nome e código (ROB-93)", () => {
  assert.equal(casaCliente(cliente(), "12345678"), true, "começo do documento");
  assert.equal(casaCliente(cliente(), "000199"), true, "fim do documento (últimos dígitos do CNPJ)");
  assert.equal(casaCliente(cliente(), "99999"), true, "telefone, sem a máscara");
  assert.equal(casaCliente(cliente({ telefone: undefined, fones: "7133334444 7199998888" }), "3333"), true, "telefone e celular do cadastro");
  assert.equal(casaCliente(cliente({ telefone: undefined, fones: "7133334444 7199998888" }), "98888"), true);
  assert.equal(casaCliente(cliente(), "55555"), false);
  // ROB-93: «123» acha «Loja 123» (o nome entra no `buscaTexto`, pessoas.go:361), como no servidor
  assert.equal(casaCliente(cliente({ nome: "Loja 123", documento: "99887766000100", telefone: "7130000000" }), "123"), true, "nome com número");
  assert.equal(casaCliente(cliente({ nome: "Loja 456", documento: "99123766000100", telefone: "7130000000" }), "123"), true, "documento com o número");
  assert.equal(casaCliente(cliente({ nome: "Loja 456", documento: "99887766000100", telefone: "7130000000" }), "123"), false, "nem o nome, nem o documento, nem o telefone");
  assert.equal(casaCliente(cliente({ documento: "12345678000199", documentoFormatado: "12.345.678/0001-99" }), "345.678"), true, "o documento formatado também é indexado");
  assert.equal(casaCliente(cliente({ documento: "12345678000199" }), "12.345.678/0001-99"), true, "documento formatado digitado, sem o formatado do cadastro (o aparelho o monta)");
  assert.equal(casaCliente(cliente({ nome: "Loja", codigo: 4821 }), "4821"), true, "código do cliente (o do cache do aparelho é número)");
  assert.equal(casaCliente(cliente({ nome: "Loja", codigo: 4821 }), "482"), true, "contido no código");
  assert.equal(casaCliente(cliente({ nome: "Loja", codigo: 4821 }), "7777"), false);
  // os telefones do cadastro entram separados: um número não atravessa o fim do telefone e o começo do celular
  assert.equal(casaCliente(cliente({ telefone: undefined, fones: "7133334444 7199998888" }), "44447199"), false);
  // documento sem telefone: não quebra
  assert.equal(casaCliente(cliente({ telefone: undefined }), "99999"), false);
});

test("casaCliente: com letras, todas as palavras em qualquer ordem e sem acento (pessoas.go:519), no nome e razão social; cidade e bairro não acham (ROB-93)", () => {
  assert.equal(casaCliente(cliente(), "mercearia jorge"), true);
  assert.equal(casaCliente(cliente(), "JORGE mercearia"), true);
  assert.equal(casaCliente(cliente(), "sao jorge"), true, "sem acento");
  assert.equal(casaCliente(cliente(), "filhos"), true, "razão social");
  // ROB-93: o `buscaTexto` (pessoas.go:361) não tem cidade nem bairro; o e-mail ele tem, mas o `CampoCliente` do cache não o traz (PENDENCIAS.md)
  assert.equal(casaCliente(cliente(), "salvador"), false, "cidade não acha");
  assert.equal(casaCliente(cliente({ bairro: "Pituba" }), "pituba mercearia"), false, "bairro não acha");
  assert.equal(casaCliente(cliente({ bairro: "Pituba" }), "mercearia"), true, "o nome continua achando com o bairro presente");
  assert.equal(casaCliente(cliente(), "mercearia padaria"), false, "falta uma palavra");
  assert.equal(casaCliente(cliente({ razaoSocial: undefined }), "filhos"), false);
  assert.equal(casaCliente(cliente(), "  mercearia  "), true, "espaços nas pontas");
});

test("casaCliente: palavra com número e palavra com letras juntas, todas contidas no mesmo texto (o documento está em `buscaTexto`, pessoas.go:361)", () => {
  assert.equal(casaCliente(cliente(), "mercearia 12345678000199"), true);
  assert.equal(casaCliente(cliente(), "mercearia 1234"), true);
  assert.equal(casaCliente(cliente(), "padaria 1234"), false);
});

const item2 = (id, nome, estoque, extra = {}) => ({ id, nome, codigo: `C${id}`, codigo_barras: "", grupo_id: null, grupo_nome: "", unidade: "UN", estoque, tipo: "produto", variacoes: [], precos: [], ...extra });

test("CAMPO-01: «Com estoque» e o vendedor sem sinal usam o saldo que não venceu", () => {
  const vencido = [{ validade: "2000-01-01", saldo: "5" }];
  const lista = [
    item2("x", "Vencido com par", "5", { validades: vencido, alternativas: [{ item_id: "z" }] }),
    item2("y", "Vencido sem par", "5", { validades: vencido }),
    item2("z", "Bom", "3"),
  ];
  const base = { loja_id: "l", visao_completa: false, sincronizado_em: "", filtrar_estoque: true };
  const ids = (c, b = base) => filtrarCatalogo(lista, c, b).items.map((i) => i.id);
  assert.deepEqual(ids({}), ["z", "x"]);
  assert.deepEqual(ids({ com_estoque: true }), ["z"]);
  assert.deepEqual(ids({ para_cliente: true }), ["z"]);
  assert.deepEqual(ids({}, { ...base, visao_completa: true }), ["z", "x", "y"]);
  assert.deepEqual(ids({}, { ...base, filtrar_estoque: false }), ["z", "x", "y"]);
});

test("CAMPO-01: a linha sem saldo que só existia pelo alternativo sai quando ele é desativado", () => {
  // o alternativo saiu do catálogo do aparelho; a linha de origem não mudou no servidor e continua guardada com «0»
  const lista = [item2("x", "Zerado com par desativado", "0", { alternativas: [{ item_id: "z" }] }), item2("w", "Bom", "3")];
  const base = { loja_id: "l", visao_completa: false, sincronizado_em: "", filtrar_estoque: true };
  assert.deepEqual(filtrarCatalogo(lista, {}, base).items.map((i) => i.id), ["w"]);
  assert.deepEqual(filtrarCatalogo(lista, { para_cliente: true }, base).items.map((i) => i.id), ["w"]);
});
