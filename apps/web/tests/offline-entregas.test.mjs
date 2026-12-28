import assert from "node:assert/strict";
import test, { mock } from "node:test";
import { carregar } from "./offline-ambiente.mjs";
import { lerOpenApi } from "./contrato-openapi.mjs";

// TEST-93: a máquina de estados das entregas sem sinal. O aparelho repete, em TypeScript (`lib/offline/entregas-regras.ts`), o que o servidor decide
// em Go (`api/internal/entregas/rua.go`, base `integracao/lote-37`): se as duas divergirem, o entregador vê um estado sem sinal e outro quando
// o sinal volta. Os valores esperados NÃO saem do código testado: cada bloco cita a regra do servidor de onde vêm.
//   - separar:      rua.go:42-112 (`Separar`: `quantidade >= $3`, «pronta» quando não falta nada; só em `separando`/`pronta`; `conferida_papel` marca tudo)
//   - sair:         rua.go:130-177 (`Sair`: `em_rota`/`concluida` não mudam; só `separando`/`pronta` saem)
//   - chegou:       rua.go:321-352 (`Chegou`: só `pendente`/`adiada`; `iniciarRota` antes)
//   - adiar:        rua.go:373-401 (`Adiar`: só `pendente`/`chegou`; `paraOFim`: vai para o fim da rota)
//   - nao-entregue: rua.go:417-489 (`NaoEntregue`: `tentar_hoje` → `adiada` no fim; `voltar` → `nao_entregue` + `concluirSeTerminou`)
//   - entregar:     rua.go:585-730 (`Entregar`: sem valor a receber não há forma; «não recebi» grava 0; valor vazio = o a receber inteiro)
//   - corpos:       o corpo exato de cada ação é daqui; o contrato com o OpenAPI do servidor é o `entregas-contrato.test.mjs` (TEST-95; antes lia o `schema.d.ts`)
// ROB-97: a cópia local NÃO pinta o que o servidor recusa (409/422) nem o que ele não faz (achados A–E do TEST-93 em `PENDENCIAS.md`); o envio (`corpoDe`) sobe igual
// e quem decide continua sendo o servidor. Ainda DIFEREM do servidor (cada teste diz «regra do aparelho, difere do servidor»): o limite ao pedido e o id
// desconhecido (só limitam/ignoram, achado A), a entrega sem forma ou acima do devido (F: a TELA já barra o valor e o nome inválidos, ROB-99, mas a cópia local ainda aceita) e a numeração da ordem (H).
// O código é o de produção (`lib/offline/entregas-regras.ts`): o `carregar` do TEST-89 resolve os imports.

const { aplicarLocal, corpoDe, proximoSeparado, textoBipe, RECEBEU_NOME_MAX, valorRecebidoValido, FORMAS_RECEBIMENTO, MOTIVOS_NAO_ENTREGUE, mostraValorRecebido, provaPronta, lerProva, cargaAberta, paradaAberta, resumoSeparacao, completa, encerrada, noFim, recontar } = await carregar("lib/offline/entregas-regras.ts");

const AGORA = "2026-12-10T12:00:00.000Z";
const PONTO = { em: "2026-12-10T11:30:00.000Z", lat: -12.97, lng: -38.5, precisao_m: 12 };
mock.timers.enable({ apis: ["Date"], now: new Date(AGORA) });

/** Uma parada com um item: `quantidade` do pedido, `separado` até agora e o `a_receber` da venda. */
const parada = (id, ordem, extra = {}) => ({
  id,
  ordem,
  status: "pendente",
  a_receber: "0.00",
  valor_recebido: "0.00",
  forma_recebimento: "",
  motivo: "",
  itens: [{ id: `i-${id}`, quantidade: "5.000", separado: "0.000" }],
  ...extra,
});
const carga = (extra = {}, paradas = [parada("a", 1), parada("b", 2), parada("c", 3)]) => ({
  id: "carga-1",
  status: "separando",
  conferida_papel: false,
  entregues: 0,
  nao_entregues: 0,
  recebido: "0.00",
  paradas,
  ...extra,
});
const emRota = (paradas, extra = {}) => carga({ status: "em_rota", saiu_em: "2026-12-10T08:00:00.000Z", ...extra }, paradas);
const de = (c, id) => c.paradas.find((p) => p.id === id);
const ordem = (c) => c.paradas.map((p) => p.id).join("");
const prova = { recebeu_nome: "Maria", foto: "data:image/png;base64,xx", ponto: PONTO };

// ---------- separar ----------

test("separar: grava o separado com 3 casas e mantém a carga em «separando» enquanto falta item", () => {
  const c = carga();
  const r = aplicarLocal(c, { tipo: "separar", itens: [{ id: "i-a", separado: 2 }] });
  assert.equal(de(r, "a").itens[0].separado, "2.000");
  assert.equal(de(r, "b").itens[0].separado, "0.000", "as outras linhas não mudam");
  assert.equal(r.status, "separando");
});

test("separar: nunca passa da quantidade do pedido (o aparelho limita; o servidor recusa — regra do aparelho, difere do servidor)", () => {
  const r = aplicarLocal(carga(), { tipo: "separar", itens: [{ id: "i-a", separado: 99 }] });
  assert.equal(de(r, "a").itens[0].separado, "5.000");
  // rua.go:75: `UPDATE … WHERE quantidade >= $3` com 0 linhas afetadas vira 422 «quantidade maior que a do pedido»; o aparelho só limita
});

test("separar: linha completa em todas as paradas leva a carga a «pronta»; tirar um item volta a «separando»", () => {
  const todas = ["a", "b", "c"].map((id) => ({ id: `i-${id}`, separado: 5 }));
  const pronta = aplicarLocal(carga(), { tipo: "separar", itens: todas });
  assert.equal(pronta.status, "pronta");
  const menos = aplicarLocal(pronta, { tipo: "separar", itens: [{ id: "i-b", separado: 4 }] });
  assert.equal(menos.status, "separando");
  assert.equal(de(menos, "b").itens[0].separado, "4.000");
});

test("separar: com 2 paradas e 2 linhas, só a última linha completa fecha a carga", () => {
  const c = carga({}, [parada("a", 1), parada("b", 2)]);
  const meio = aplicarLocal(c, { tipo: "separar", itens: [{ id: "i-a", separado: 5 }] });
  assert.equal(meio.status, "separando");
  assert.equal(aplicarLocal(meio, { tipo: "separar", itens: [{ id: "i-b", separado: 5 }] }).status, "pronta");
});

test("separar: o id que não é da carga é ignorado (o servidor responde 422 — regra do aparelho, difere do servidor)", () => {
  const c = carga();
  assert.deepEqual(aplicarLocal(c, { tipo: "separar", itens: [{ id: "x", separado: 1 }] }), c);
});

test("separar: fora de «separando» e «pronta» a carga fica como está (o servidor devolve 409 «já saiu», rua.go:58 — ROB-97)", () => {
  for (const status of ["em_rota", "concluida", "cancelada"]) {
    const c = carga({ status }, [parada("a", 1)]);
    assert.deepEqual(aplicarLocal(c, { tipo: "separar", itens: [{ id: "i-a", separado: 1 }] }), c, status);
  }
});

test("separar: valor negativo ou não finito é ignorado, o separado de antes fica (o servidor devolve 422, rua.go:75 — ROB-97)", () => {
  const c = carga({}, [parada("a", 1, { itens: [{ id: "i-a", quantidade: "5.000", separado: "2.000" }] })]);
  for (const v of [-1, NaN, Infinity, -Infinity]) assert.deepEqual(aplicarLocal(c, { tipo: "separar", itens: [{ id: "i-a", separado: v }] }), c, String(v));
  // a linha boa do mesmo pedido continua valendo; só a inválida some
  const duas = carga({}, [parada("a", 1), parada("b", 2)]);
  const r = aplicarLocal(duas, { tipo: "separar", itens: [{ id: "i-a", separado: -3 }, { id: "i-b", separado: 4 }] });
  assert.deepEqual([de(r, "a").itens[0].separado, de(r, "b").itens[0].separado], ["0.000", "4.000"]);
  assert.equal(aplicarLocal(c, { tipo: "separar", itens: [{ id: "i-a", separado: 0 }] }).paradas[0].itens[0].separado, "0.000", "zero vale");
});

// ---------- papel ----------

test("papel: «já conferi no papel» marca tudo como separado e a carga como «pronta»", () => {
  const r = aplicarLocal(carga(), { tipo: "papel" });
  assert.equal(r.conferida_papel, true);
  assert.equal(r.status, "pronta");
  for (const p of r.paradas) assert.equal(p.itens[0].separado, p.itens[0].quantidade);
});

test("papel: já «pronta» continua «pronta»; fora de «separando» e «pronta» nada muda (o servidor devolve 409, rua.go:58 — ROB-97)", () => {
  assert.equal(aplicarLocal(carga({ status: "pronta" }), { tipo: "papel" }).status, "pronta");
  for (const status of ["em_rota", "concluida", "cancelada"]) {
    const c = carga({ status }, [parada("a", 1)]);
    assert.deepEqual(aplicarLocal(c, { tipo: "papel" }), c, status);
  }
});

// ---------- sair ----------

test("sair: só sai de «separando» ou «pronta» e guarda o instante", () => {
  for (const status of ["separando", "pronta"]) {
    const r = aplicarLocal(carga({ status }), { tipo: "sair" });
    assert.equal(r.status, "em_rota", status);
    assert.equal(r.saiu_em, AGORA, "o instante é o do aparelho");
  }
});

test("sair: «em_rota», «concluida» e «cancelada» não mudam (nem o instante da saída)", () => {
  for (const status of ["em_rota", "concluida", "cancelada"]) {
    const c = carga({ status, saiu_em: "2026-12-10T08:00:00.000Z" });
    assert.deepEqual(aplicarLocal(c, { tipo: "sair" }), c, status);
  }
});

// ---------- rota ----------

test("rota: a nova ordem renumera de 1 a n e ordena as paradas", () => {
  const r = aplicarLocal(carga(), { tipo: "rota", paradas: ["c", "a", "b"] });
  assert.equal(ordem(r), "cab");
  assert.deepEqual(r.paradas.map((p) => p.ordem), [1, 2, 3]);
});

test("rota: carga concluída ou cancelada não muda a ordem (o servidor devolve 409, rua.go:193 — ROB-97); em rota muda", () => {
  for (const status of ["concluida", "cancelada"]) {
    const c = carga({ status });
    assert.deepEqual(aplicarLocal(c, { tipo: "rota", paradas: ["c", "a", "b"] }), c, status);
  }
  assert.equal(ordem(aplicarLocal(emRota([parada("a", 1), parada("b", 2)]), { tipo: "rota", paradas: ["b", "a"] })), "ba");
});

// ---------- chegou ----------

test("chegou: só de «pendente» ou «adiada»; usa o instante do ponto e põe a carga em rota", () => {
  for (const status of ["pendente", "adiada"]) {
    const r = aplicarLocal(carga({}, [parada("a", 1, { status })]), { tipo: "chegou", parada: "a", ponto: PONTO });
    assert.equal(de(r, "a").status, "chegou", status);
    assert.equal(de(r, "a").chegou_em, PONTO.em);
    assert.equal(r.status, "em_rota", "iniciarRota: rua.go:355");
    assert.equal(r.saiu_em, AGORA);
  }
});

test("chegou: sem instante no ponto usa o do aparelho; já «chegou» e as encerradas não mudam", () => {
  const sem = aplicarLocal(carga(), { tipo: "chegou", parada: "a", ponto: {} });
  assert.equal(de(sem, "a").chegou_em, AGORA);
  for (const status of ["chegou", "entregue", "nao_entregue"]) {
    const c = emRota([parada("a", 1, { status, chegou_em: "antes" })]);
    assert.deepEqual(de(aplicarLocal(c, { tipo: "chegou", parada: "a", ponto: PONTO }), "a"), de(c, "a"), status);
  }
});

test("chegou: só a parada pedida muda, as outras ficam como estão", () => {
  const r = aplicarLocal(carga(), { tipo: "chegou", parada: "b", ponto: PONTO });
  assert.deepEqual([de(r, "a").status, de(r, "b").status, de(r, "c").status], ["pendente", "chegou", "pendente"]);
});

test("ações da parada em carga concluída ou cancelada não mudam nada (o servidor devolve 409 «já foi encerrada» — ROB-97)", () => {
  // rua.go:337 (chegou), :384 (adiar), :437 (nao-entregue)
  const acoes = [
    { tipo: "chegou", parada: "a", ponto: PONTO },
    { tipo: "adiar", parada: "a", motivo: "m", ponto: PONTO },
    { tipo: "nao-entregue", parada: "a", motivo: "m", depois: "voltar", ponto: PONTO },
    { tipo: "nao-entregue", parada: "a", motivo: "m", depois: "tentar_hoje", ponto: PONTO },
  ];
  for (const status of ["cancelada", "concluida"]) {
    const c = carga({ status });
    for (const a of acoes) assert.deepEqual(aplicarLocal(c, a), c, `${a.tipo} ${a.depois ?? ""} em ${status}`);
  }
});

// ---------- adiar ----------

test("adiar: a parada vai para o fim, a ordem é renumerada de 1 a n e o motivo fica", () => {
  const r = aplicarLocal(carga(), { tipo: "adiar", parada: "a", motivo: "cliente pediu", ponto: PONTO });
  assert.equal(ordem(r), "bca");
  assert.deepEqual(r.paradas.map((p) => p.ordem), [1, 2, 3]);
  assert.equal(de(r, "a").status, "adiada");
  assert.equal(de(r, "a").motivo, "cliente pediu");
  assert.equal(r.status, "em_rota");
});

test("adiar: sem motivo grava vazio; vale de «pendente» e de «chegou»; a última parada continua no fim", () => {
  const r = aplicarLocal(carga({}, [parada("a", 1), parada("b", 2, { status: "chegou" })]), { tipo: "adiar", parada: "b", ponto: PONTO });
  assert.equal(de(r, "b").status, "adiada");
  assert.equal(de(r, "b").motivo, "");
  assert.equal(ordem(r), "ab");
});

test("adiar: parada «adiada» ou encerrada não muda nada, nem a ordem (o servidor não faz nada, rua.go:386 — ROB-97)", () => {
  const c = emRota([parada("a", 1, { status: "adiada", motivo: "antes" }), parada("b", 2), parada("c", 3, { status: "entregue" }), parada("d", 4, { status: "nao_entregue" })]);
  for (const id of ["a", "c", "d"]) assert.deepEqual(aplicarLocal(c, { tipo: "adiar", parada: id, motivo: "outro", ponto: PONTO }), c, id);
});

// ---------- nao-entregue ----------

test("nao-entregue + tentar_hoje: volta a «adiada», vai para o fim e a carga segue aberta", () => {
  const r = aplicarLocal(carga(), { tipo: "nao-entregue", parada: "a", motivo: "ausente", depois: "tentar_hoje", ponto: PONTO });
  const p = de(r, "a");
  assert.equal(p.status, "adiada");
  assert.equal(p.depois, "tentar_hoje");
  assert.equal(p.motivo, "ausente");
  assert.equal(p.concluida_em, undefined, "não encerra");
  assert.equal(ordem(r), "bca");
  assert.equal(r.nao_entregues, 0);
  assert.equal(r.status, "em_rota");
});

test("nao-entregue + voltar: encerra a parada, conta o retorno e guarda se há foto", () => {
  const r = aplicarLocal(carga(), { tipo: "nao-entregue", parada: "a", motivo: "fechado", depois: "voltar", foto: "data:image/png;base64,xx", ponto: PONTO });
  const p = de(r, "a");
  assert.equal(p.status, "nao_entregue");
  assert.equal(p.depois, "voltar");
  assert.equal(p.concluida_em, PONTO.em);
  assert.equal(p.tem_foto, true);
  assert.equal(r.nao_entregues, 1);
  assert.equal(r.status, "em_rota", "ainda há paradas abertas");
  assert.equal(ordem(r), "abc", "não vai para o fim");
});

test("nao-entregue + voltar: sem foto mantém o `tem_foto` que já havia; a última parada fecha a carga («concluida»)", () => {
  const c = emRota([parada("a", 1, { status: "entregue" }), parada("b", 2, { tem_foto: true })]);
  const r = aplicarLocal(c, { tipo: "nao-entregue", parada: "b", motivo: "recusou", depois: "voltar", ponto: {} });
  assert.equal(de(r, "b").tem_foto, true);
  assert.equal(de(r, "b").concluida_em, AGORA);
  assert.equal(r.status, "concluida", "rua.go:361 `concluirSeTerminou`");
});

test("nao-entregue em parada já encerrada não reabre nem sobrescreve (o servidor repete sem efeito ou devolve 409, rua.go:440-443 — ROB-97)", () => {
  const c = emRota([parada("a", 1, { status: "nao_entregue", depois: "voltar", motivo: "antes" }), parada("b", 2, { status: "entregue" }), parada("c", 3)]);
  for (const id of ["a", "b"]) {
    for (const depois of ["tentar_hoje", "voltar"]) assert.deepEqual(aplicarLocal(c, { tipo: "nao-entregue", parada: id, motivo: "x", depois, ponto: PONTO }), c, `${id} ${depois}`);
  }
});

// ---------- entregar ----------

test("entregar sem valor a receber: não pede forma e grava 0.00, mesmo que venha uma forma", () => {
  const c = carga({}, [parada("a", 1, { a_receber: "0.00" }), parada("b", 2)]);
  const r = aplicarLocal(c, { tipo: "entregar", parada: "a", forma: "dinheiro", valor: "30", ...prova });
  const p = de(r, "a");
  assert.equal(p.status, "entregue");
  assert.equal(p.forma_recebimento, "", "rua.go:632-636: o aparelho zera a forma; o servidor responde 422 se vier forma sem valor a receber (regra do aparelho, difere do servidor)");
  assert.equal(p.valor_recebido, "0.00");
  assert.equal(p.recebeu_nome, "Maria");
  assert.equal(p.concluida_em, PONTO.em);
  assert.equal(p.tem_foto, true);
  assert.equal(p.tem_assinatura, false);
  assert.equal(r.status, "em_rota");
});

test("entregar com «não recebi»: grava a forma e 0.00", () => {
  const c = carga({}, [parada("a", 1, { a_receber: "80.00" })]);
  const p = de(aplicarLocal(c, { tipo: "entregar", parada: "a", forma: "nao_recebi", ...prova }), "a");
  assert.equal(p.forma_recebimento, "nao_recebi");
  assert.equal(p.valor_recebido, "0.00");
});

test("entregar sem valor digitado: recebe o a receber inteiro, com a forma escolhida", () => {
  const c = carga({}, [parada("a", 1, { a_receber: "80.00" })]);
  for (const forma of ["dinheiro", "pix", "cartao"]) {
    const p = de(aplicarLocal(c, { tipo: "entregar", parada: "a", forma, ...prova }), "a");
    assert.equal(p.forma_recebimento, forma);
    assert.equal(p.valor_recebido, "80.00", forma);
  }
  const branco = de(aplicarLocal(c, { tipo: "entregar", parada: "a", forma: "pix", valor: "   ", ...prova }), "a");
  assert.equal(branco.valor_recebido, "80.00", "valor em branco = tudo (rua.go:641-644)");
});

test("entregar com valor digitado: usa o valor (vírgula do Brasil e milhar), com 2 casas", () => {
  const c = carga({}, [parada("a", 1, { a_receber: "1500.00" })]);
  const val = (valor) => de(aplicarLocal(c, { tipo: "entregar", parada: "a", forma: "dinheiro", valor, ...prova }), "a").valor_recebido;
  assert.equal(val("40"), "40.00");
  assert.equal(val("40,5"), "40.50");
  assert.equal(val("1.250,75"), "1250.75");
  assert.equal(val("40.50"), "40.50");
});

test("entregar: assinatura marca `tem_assinatura`; sem foto `tem_foto` é falso", () => {
  const p = de(aplicarLocal(carga(), { tipo: "entregar", parada: "a", recebeu_nome: "Zé", assinatura: "data:image/png;base64,yy", ponto: PONTO }), "a");
  assert.equal(p.tem_assinatura, true);
  assert.equal(p.tem_foto, false);
});

test("entregar: o recebido da carga soma só as paradas entregues; a última fecha a carga («concluida»)", () => {
  const c = carga({}, [parada("a", 1, { a_receber: "80.00" }), parada("b", 2, { a_receber: "20.50" })]);
  const um = aplicarLocal(c, { tipo: "entregar", parada: "a", forma: "pix", ...prova });
  assert.deepEqual([um.entregues, um.nao_entregues, um.recebido, um.status], [1, 0, "80.00", "em_rota"]);
  const dois = aplicarLocal(um, { tipo: "entregar", parada: "b", forma: "dinheiro", valor: "10", ...prova });
  assert.deepEqual([dois.entregues, dois.recebido, dois.status], [2, "90.00", "concluida"]);
});

test("entregar em parada «nao_entregue» ou em carga cancelada não muda nada; em parada já «entregue» mantém o que foi feito (rua.go:618-624 — ROB-97)", () => {
  const volta = emRota([parada("a", 1, { status: "nao_entregue" }), parada("b", 2)]);
  assert.deepEqual(aplicarLocal(volta, { tipo: "entregar", parada: "a", ...prova }), volta, "409: «marcada como não entregue»");
  const feita = emRota([parada("a", 1, { status: "entregue", recebeu_nome: "Zé", a_receber: "80.00", valor_recebido: "80.00", forma_recebimento: "pix" }), parada("b", 2)]);
  assert.deepEqual(aplicarLocal(feita, { tipo: "entregar", parada: "a", forma: "dinheiro", valor: "10", ...prova }), feita, "reenvio: o que já foi feito vale");
  const cancelada = carga({ status: "cancelada" });
  assert.deepEqual(aplicarLocal(cancelada, { tipo: "entregar", parada: "a", ...prova }), cancelada, "409: «carga cancelada»");
});

test("entregar sem forma com valor a receber e valor acima do devido: a cópia local aceita (o servidor recusa; a tela da prova já não deixa chegar aqui, ROB-99 — regra do aparelho, difere do servidor)", () => {
  const c = carga({}, [parada("a", 1, { a_receber: "80.00" })]);
  // rua.go:637: `forma == ""` com valor a receber é 422; o aparelho grava «entregue» com forma vazia e 0.00
  const semForma = de(aplicarLocal(c, { tipo: "entregar", parada: "a", ...prova }), "a");
  assert.deepEqual([semForma.status, semForma.forma_recebimento, semForma.valor_recebido], ["entregue", "", "0.00"]);
  // rua.go:645: valor acima do a receber é 422
  assert.equal(de(aplicarLocal(c, { tipo: "entregar", parada: "a", forma: "dinheiro", valor: "999", ...prova }), "a").valor_recebido, "999.00");
});

// ---------- idempotência ----------

test("repetir a mesma ação não muda o resultado (a fila pode reenviar e o aparelho reaplicar)", () => {
  const abertas = emRota([parada("a", 1, { a_receber: "80.00" }), parada("b", 2), parada("c", 3)]);
  const acoes = [
    { tipo: "separar", itens: [{ id: "i-a", separado: 3 }], base: carga() },
    { tipo: "papel", base: carga() },
    { tipo: "sair", base: carga() },
    { tipo: "rota", paradas: ["c", "b", "a"], base: carga() },
    { tipo: "chegou", parada: "a", ponto: PONTO, base: carga() },
    { tipo: "adiar", parada: "a", motivo: "m", ponto: PONTO, base: abertas },
    { tipo: "nao-entregue", parada: "a", motivo: "m", depois: "tentar_hoje", ponto: PONTO, base: abertas },
    { tipo: "nao-entregue", parada: "a", motivo: "m", depois: "voltar", foto: "f", ponto: PONTO, base: abertas },
    { tipo: "entregar", parada: "a", forma: "dinheiro", valor: "50", ...prova, base: abertas },
  ];
  for (const { base, ...a } of acoes) {
    const uma = aplicarLocal(base, a);
    assert.deepEqual(aplicarLocal(uma, a), uma, `${a.tipo}${a.depois ? ` (${a.depois})` : ""}`);
    assert.deepEqual(aplicarLocal(aplicarLocal(uma, a), a), uma, `${a.tipo} três vezes`);
  }
});

test("a ação não muda a carga recebida (a cópia local é nova)", () => {
  const c = carga();
  const antes = structuredClone(c);
  aplicarLocal(c, { tipo: "adiar", parada: "a", ponto: PONTO });
  aplicarLocal(c, { tipo: "separar", itens: [{ id: "i-a", separado: 1 }] });
  aplicarLocal(c, { tipo: "entregar", parada: "a", ...prova });
  assert.deepEqual(c, antes);
});

// ---------- ajudantes ----------

test("noFim: manda a parada para o fim e renumera as outras sem trocar a ordem entre elas", () => {
  const r = noFim(carga(), "a");
  assert.equal(r.map((p) => p.id).join(""), "bca");
  assert.deepEqual(r.map((p) => p.ordem), [1, 2, 3]);
  assert.equal(noFim(carga(), "c").map((p) => p.id).join(""), "abc", "a última continua onde está");
});

test("recontar: entregues, não entregues e recebido (só das entregues); conclui só a carga em rota", () => {
  const ps = [
    parada("a", 1, { status: "entregue", valor_recebido: "10.10" }),
    parada("b", 2, { status: "entregue", valor_recebido: "0.20" }),
    parada("c", 3, { status: "nao_entregue", valor_recebido: "99.00" }),
  ];
  const r = recontar(emRota(ps));
  assert.deepEqual([r.entregues, r.nao_entregues, r.recebido, r.status], [2, 1, "10.30", "concluida"]);
  assert.equal(recontar(carga({ status: "pronta" }, ps)).status, "pronta", "só «em_rota» conclui");
  assert.equal(recontar(emRota([...ps, parada("d", 4, { status: "adiada" })])).status, "em_rota", "adiada ainda é aberta");
});

test("completa, encerrada, cargaAberta e paradaAberta", () => {
  assert.equal(completa(carga()), false);
  assert.equal(completa(carga({}, [parada("a", 1, { itens: [{ id: "x", quantidade: "2.000", separado: "2.500" }] })])), true, "separado ≥ quantidade");
  assert.equal(completa(carga({}, [])), true, "sem paradas, nada falta");
  assert.deepEqual(["pendente", "chegou", "adiada", "entregue", "nao_entregue"].map((status) => encerrada({ status })), [false, false, false, true, true]);
  assert.deepEqual(["pendente", "adiada", "entregue", "nao_entregue"].map((status) => paradaAberta({ status })), [true, true, false, false]);
  assert.deepEqual(["separando", "pronta", "em_rota", "concluida", "cancelada"].map((status) => cargaAberta({ status })), [true, true, true, false, false]);
});

test("resumoSeparacao: linhas, completas, total e feitas (o excesso não conta além da quantidade)", () => {
  const c = carga({}, [
    parada("a", 1, { itens: [{ id: "1", quantidade: "5.000", separado: "5.000" }, { id: "2", quantidade: "2.500", separado: "1.000" }] }),
    parada("b", 2, { itens: [{ id: "3", quantidade: "3.000", separado: "9.000" }] }),
  ]);
  assert.deepEqual(resumoSeparacao(c), { linhas: 3, completas: 2, total: 10.5, feitas: 9 });
  assert.deepEqual(resumoSeparacao(carga({}, [])), { linhas: 0, completas: 0, total: 0, feitas: 0 });
});

// ---------- corpoDe: o que sobe para o servidor ----------

// O contrato (método, rota, campos, enum, tamanhos e faixas contra o `openapi.json`) é conferido em `entregas-contrato.test.mjs` (TEST-95).

test("corpoDe: o corpo exato de cada ação (nomes do servidor, o ponto nos campos planos)", () => {
  const P = { em: PONTO.em, lat: PONTO.lat, lng: PONTO.lng, precisao_m: PONTO.precisao_m };
  assert.deepEqual(corpoDe({ tipo: "separar", itens: [{ id: "i-a", separado: 2.5 }, { id: "i-b", separado: 0 }] }), { metodo: "PUT", sufixo: "/separacao", corpo: { itens: [{ id: "i-a", separado: "2.5" }, { id: "i-b", separado: "0" }] } });
  assert.deepEqual(corpoDe({ tipo: "papel" }), { metodo: "PUT", sufixo: "/separacao", corpo: { conferida_papel: true } });
  assert.deepEqual(corpoDe({ tipo: "sair" }), { metodo: "POST", sufixo: "/sair" });
  assert.deepEqual(corpoDe({ tipo: "rota", paradas: ["c", "a"] }), { metodo: "PUT", sufixo: "/rota", corpo: { paradas: ["c", "a"] } });
  assert.deepEqual(corpoDe({ tipo: "chegou", parada: "p1", ponto: PONTO }), { metodo: "POST", sufixo: "/paradas/p1/chegou", corpo: P });
  assert.deepEqual(corpoDe({ tipo: "adiar", parada: "p1", motivo: "m", ponto: PONTO }), { metodo: "POST", sufixo: "/paradas/p1/adiar", corpo: { ...P, motivo: "m" } });
  assert.deepEqual(corpoDe({ tipo: "nao-entregue", parada: "p1", motivo: "m", depois: "tentar_hoje", foto: "f", ponto: PONTO }), { metodo: "POST", sufixo: "/paradas/p1/nao-entregue", corpo: { ...P, motivo: "m", depois: "tentar_hoje", foto: "f" } });
  assert.deepEqual(
    corpoDe({ tipo: "entregar", parada: "p1", recebeu_nome: "Maria", foto: "f", assinatura: "s", forma: "pix", valor: "10", ponto: PONTO }),
    { metodo: "POST", sufixo: "/paradas/p1/entregar", corpo: { ...P, recebeu_nome: "Maria", foto: "f", assinatura: "s", forma_recebimento: "pix", valor_recebido: "10" } },
  );
});

test("corpoDe: o ponto sem GPS sobe com os campos vazios; a forma e o valor da entrega são opcionais", () => {
  const sem = corpoDe({ tipo: "chegou", parada: "p1", ponto: {} }).corpo;
  assert.deepEqual(sem, { em: undefined, lat: undefined, lng: undefined, precisao_m: undefined });
  assert.equal(JSON.stringify(sem), "{}", "no JSON os campos vazios somem");
  const ent = corpoDe({ tipo: "entregar", parada: "p1", recebeu_nome: "Maria", ponto: {} }).corpo;
  assert.equal(JSON.stringify(ent), '{"recebeu_nome":"Maria"}');
});

test("corpoDe separar: o número sobe com no máximo 3 casas, como o servidor exige (ROB-95; 0,1 + 0,2 sobe como «0.3»)", () => {
  // rua.go:71: `v.Exponent() < -3` é 422. Antes (TEST-93, achado G) o aparelho mandava `String(0.1 + 0.2)` = "0.30000000000000004" e o item ia para «revisão».
  const sep = (n) => corpoDe({ tipo: "separar", itens: [{ id: "i-a", separado: n }] }).corpo.itens[0].separado;
  assert.equal(sep(0.1 + 0.2), "0.3");
  assert.equal(sep(0.118 + 1), "1.118", "o +1 do leitor de código");
  assert.equal(sep(2), "2", "inteiro continua inteiro");
  assert.equal(sep(0), "0");
  assert.equal(sep(2.5), "2.5");
  assert.equal(sep(1.0005), "1.001", "mais de 3 casas arredonda para 3");
});

test("corpoDe separar: o envio sobe igual mesmo quando a cópia local não pinta o valor (ROB-97: quem recusa é o servidor, e o item vai para «revisão»)", () => {
  const sep = (n) => corpoDe({ tipo: "separar", itens: [{ id: "i-a", separado: n }] }).corpo.itens[0].separado;
  assert.equal(sep(-1), "-1");
  assert.equal(sep(99), "99", "acima do pedido: o aparelho só limita a cópia local (achado A)");
});

test("corpoDe separar: todo valor de 3 casas de 0,001 a 1,999 somado a 1 sobe com no máximo 3 casas (o servidor aceita)", () => {
  for (let k = 1; k <= 1999; k++) {
    const v = corpoDe({ tipo: "separar", itens: [{ id: "i-a", separado: k / 1000 + 1 }] }).corpo.itens[0].separado;
    assert.match(v, /^\d+(\.\d{1,3})?$/, `${k / 1000} + 1 sobe como «${v}»`);
  }
});

// ---------- ROB-98: o passo do leitor e dos botões «Mais um»/«Menos um» ----------
// O servidor recusa separado acima do pedido (rua.go:75: `quantidade >= $3`); o aparelho só deixa de oferecer o passo que vai falhar.

test("proximoSeparado: o passo para na quantidade do pedido (1 + 1 de 1.5 sobe 1.5; 1.5 + 1 de 2.3 sobe 2.3)", () => {
  assert.equal(proximoSeparado(1, 1.5, 1), 1.5);
  assert.equal(proximoSeparado(1.5, 2.3, 1), 2.3);
  assert.equal(proximoSeparado(2.3, 2.3, 1), 2.3, "já completo: continua igual");
});

test("proximoSeparado: 3 casas como o servidor exige (0.118 + 1 de 2 sobe 1.118, ROB-95) e inteiro continua inteiro", () => {
  assert.equal(proximoSeparado(0.118, 2, 1), 1.118);
  assert.equal(proximoSeparado(1, 5, 1), 2);
  assert.equal(String(proximoSeparado(1, 5, 1)), "2", "o corpo sobe «2», não «2.000»");
  assert.equal(corpoDe({ tipo: "separar", itens: [{ id: "i-a", separado: proximoSeparado(0.1, 5, 0.2) }] }).corpo.itens[0].separado, "0.3");
});

test("proximoSeparado: «Menos um» nunca fica abaixo de zero (0.5 - 1 vira 0)", () => {
  assert.equal(proximoSeparado(0.5, 2, -1), 0);
  assert.equal(proximoSeparado(0, 2, -1), 0);
  assert.equal(proximoSeparado(2.3, 2.3, -1), 1.3);
});

test("proximoSeparado: pedido de quantidade 0 (ou negativa) não sobe de zero", () => {
  assert.equal(proximoSeparado(0, 0, 1), 0);
  assert.equal(proximoSeparado(0, -1, 1), 0);
});

test("proximoSeparado: toda quantidade de 0.001 a 1.999, a qualquer separado, nunca passa do pedido, com no máximo 3 casas e nunca negativo", () => {
  for (let k = 1; k <= 1999; k++) {
    const q = k / 1000;
    for (const sep of [0, q / 2, q - 0.001, q]) {
      for (const passo of [1, -1]) {
        const v = proximoSeparado(Math.max(sep, 0), q, passo);
        assert.ok(v >= 0 && v <= q, `${sep} ${passo > 0 ? "+" : "-"} 1 de ${q} sobe ${v}`);
        assert.match(String(v), /^\d+(\.\d{1,3})?$/, `${sep} ${passo} de ${q} sobe «${v}»`);
      }
    }
    assert.equal(proximoSeparado(q, q, 1), q);
  }
});

test("proximoSeparado + aplicarLocal: a cópia local e o corpo do envio dizem a mesma coisa (nada vai para «revisão» por passar do pedido)", () => {
  const c = carga({}, [parada("a", 1, { itens: [{ id: "i-a", quantidade: "2.300", separado: "1.500" }] })]);
  const novo = proximoSeparado(1.5, 2.3, 1);
  const acao = { tipo: "separar", itens: [{ id: "i-a", separado: novo }] };
  assert.equal(corpoDe(acao).corpo.itens[0].separado, "2.3");
  assert.equal(de(aplicarLocal(c, acao), "a").itens[0].separado, "2.300");
  assert.equal(aplicarLocal(c, acao).status, "pronta");
});

// ---------- ROB-99: a prova de entrega barra na tela o que o servidor recusa (achado F do TEST-93) ----------
// Os valores esperados vêm de `rua.go:600-607` (`num.Moeda`: até 2 casas) e `:645-646` («maior que zero e até o a receber»), não do código testado.

test("valorRecebidoValido: vazio vale (= recebeu tudo); sem valor a receber não há campo, então nunca erra", () => {
  for (const t of ["", "   "]) assert.equal(valorRecebidoValido(t, "80.00"), undefined, JSON.stringify(t));
  for (const t of ["", "0", "abc", "999"]) assert.equal(valorRecebidoValido(t, "0.00"), undefined, `devido 0.00: ${JSON.stringify(t)}`);
});

test("valorRecebidoValido: zero, texto, negativo e formato que o servidor lê como «Número inválido» dão a mensagem do limite", () => {
  const msg = "Informe um valor maior que zero e até R$ 80,00.";
  for (const t of ["0", "0,00", "0.00", "abc", "-1", "-0,01", "1e3", "R$ 10", "10,", ",5", "1,234.56", "1.2,3", "10 20", "."]) assert.equal(valorRecebidoValido(t, "80.00"), msg, JSON.stringify(t));
});

test("valorRecebidoValido: vale até o devido, com vírgula ou ponto, e erra 1 centavo acima", () => {
  for (const t of ["10,50", "10.50", "0,01", "80", "80,00", "80.00", " 80,00 ", "7"]) assert.equal(valorRecebidoValido(t, "80.00"), undefined, JSON.stringify(t));
  assert.match(valorRecebidoValido("80,01", "80.00"), /até R\$ 80,00/);
  assert.match(valorRecebidoValido("80.01", "80.00"), /até R\$ 80,00/);
  assert.match(valorRecebidoValido("999", "80.00"), /até R\$ 80,00/);
});

test("valorRecebidoValido: centavos sem erro de ponto flutuante e milhar à brasileira", () => {
  assert.equal(valorRecebidoValido("30,10", "30.10"), undefined);
  assert.equal(valorRecebidoValido("0,30", "0.30"), undefined, "0.1 + 0.2 não entra na conta");
  assert.equal(valorRecebidoValido("1.234,50", "1234.50"), undefined, "milhar com ponto, decimal com vírgula");
  assert.match(valorRecebidoValido("1.234,51", "1234.50"), /até R\$ 1\.234,50/);
  assert.match(valorRecebidoValido("1.23,5", "1234.50"), /até R\$/, "milhar fora de lugar: o servidor recusa (DUP-121)");
});

test("valorRecebidoValido: mais de 2 casas decimais dá a mensagem do servidor («no máximo 2 casas»)", () => {
  const msg = "Informe um valor monetário com no máximo 2 casas decimais.";
  for (const t of ["10,555", "10.555", "1,000", "0,001"]) assert.equal(valorRecebidoValido(t, "80.00"), msg, JSON.stringify(t));
});

test("o que a tela deixa passar o servidor aceita: varredura de 0,01 a 80,00 em centavos", () => {
  for (let c = 1; c <= 8000; c += 7) {
    const t = (c / 100).toFixed(2);
    assert.equal(valorRecebidoValido(t, "80.00"), undefined, t);
    assert.equal(valorRecebidoValido(t.replace(".", ","), "80.00"), undefined, t);
  }
  assert.ok(valorRecebidoValido("80,01", "80.00"));
});

test("RECEBEU_NOME_MAX é o `maxLength` de `EntregarParadaInput.recebeu_nome` do openapi.json do servidor", () => {
  const api = lerOpenApi();
  const nome = api.components.schemas.EntregarParadaInput.properties.recebeu_nome;
  assert.equal(RECEBEU_NOME_MAX, nome.maxLength);
  assert.equal(nome.minLength, 1, "a tela já exige nome (trim); o servidor pede pelo menos 1");
});

test("UX-59: o aviso do bipe escreve as quantidades com vírgula (nada de «+0.8» nem «2.5 de 3»)", () => {
  assert.equal(textoBipe("Arroz", 2.2, 3, 3), "Arroz +0,8 (3 de 3)");
  assert.equal(textoBipe("Feijão", 1.5, 2.5, 4), "Feijão +1 (2,5 de 4)");
  assert.equal(textoBipe("Queijo", 0, 0.118, 2.3), "Queijo +0,118 (0,118 de 2,3)");
  assert.equal(textoBipe("Caixa", 0, 1, 10), "Caixa +1 (1 de 10)");
});

// ---------- DUP-245: formas, motivos e «a prova está pronta» são um lugar só (o entregador e o quadro do escritório importam daqui) ----------

test("FORMAS_RECEBIMENTO e MOTIVOS_NAO_ENTREGUE: a ordem e os textos que as duas telas mostram", () => {
  assert.deepEqual(FORMAS_RECEBIMENTO.map((f) => [...f]), [["pix", "Pix"], ["dinheiro", "Dinheiro"], ["cartao", "Cartão"], ["nao_recebi", "Pagamento não recebido"]]);
  assert.deepEqual([...MOTIVOS_NAO_ENTREGUE], ["Cliente ausente", "Loja fechada", "Endereço não encontrado", "Mercadoria recusada", "Sem recursos para pagamento", "Outro"]);
});

test("mostraValorRecebido: só com valor a receber e uma forma que recebeu algo", () => {
  assert.equal(mostraValorRecebido(false, "pix"), false, "nada a receber");
  assert.equal(mostraValorRecebido(true, ""), false, "sem forma");
  assert.equal(mostraValorRecebido(true, "nao_recebi"), false, "não recebi");
  for (const f of ["pix", "dinheiro", "cartao"]) assert.equal(mostraValorRecebido(true, f), true, f);
});

test("provaPronta: nome, prova (foto ou assinatura), forma quando há a receber e valor sem erro", () => {
  const ok = { nome: "Maria", foto: "data:image/jpeg;base64,xx", assinatura: null, receber: false, forma: "" };
  assert.equal(provaPronta(ok), true, "o caso completo, sem nada a receber");
  assert.equal(provaPronta({ ...ok, foto: null, assinatura: "data:image/png;base64,yy" }), true, "só a assinatura vale como prova");
  assert.equal(provaPronta({ ...ok, receber: true, forma: "pix" }), true, "a receber, com forma");
  assert.equal(provaPronta({ ...ok, receber: true, forma: "nao_recebi" }), true, "«não recebi» também é uma forma");
  assert.equal(provaPronta({ ...ok, nome: "" }), false, "sem nome");
  assert.equal(provaPronta({ ...ok, nome: "   " }), false, "nome só de espaços");
  assert.equal(provaPronta({ ...ok, foto: null }), false, "sem prova");
  assert.equal(provaPronta({ ...ok, foto: "", assinatura: "" }), false, "prova vazia");
  assert.equal(provaPronta({ ...ok, receber: true, forma: "" }), false, "a receber sem forma");
  assert.equal(provaPronta({ ...ok, receber: true, forma: "pix", erroValor: "Informe um valor maior que zero e até R$ 80,00." }), false, "com erro de valor");
  assert.equal(typeof provaPronta({ ...ok, foto: null, assinatura: null }), "boolean", "sempre boolean (a tela usa em `disabled`)");
});

// ---------- DUP-260: o que o gancho da prova (`ui/ProvaEntrega.tsx`) mostra e manda nas duas telas ----------

const PREENCHIDA = { aReceber: "80.00", nome: " Maria ", foto: "data:image/jpeg;base64,xx", assinatura: null, forma: "pix", valor: "" };
const lerCom = (extra = {}) => lerProva({ ...PREENCHIDA, ...extra });

test("lerProva: valor vazio = tudo (não sobe valor), com o nome aparado e sem `null`", () => {
  for (const valor of ["", "   "]) {
    const p = lerCom({ valor });
    assert.equal(p.pronto, true, JSON.stringify(valor));
    assert.equal(p.erroValor, undefined);
    assert.deepEqual(p.dados, { recebeu_nome: "Maria", foto: PREENCHIDA.foto, assinatura: undefined, forma: "pix", valor: undefined });
  }
});

test("lerProva: zero e acima do a receber erram e travam o «Confirmar entrega»", () => {
  for (const valor of ["0", "0,00", "80,01", "81"]) {
    const p = lerCom({ valor });
    assert.match(p.erroValor, /até R\$ 80,00/, valor);
    assert.equal(p.pronto, false, valor);
  }
});

test("lerProva: vírgula vale, e o valor sobe como foi digitado, sem os espaços das pontas", () => {
  for (const [valor, sobe] of [["10,50", "10,50"], [" 80,00 ", "80,00"], ["0,01", "0,01"]]) {
    const p = lerCom({ valor });
    assert.equal(p.pronto, true, valor);
    assert.equal(p.dados.valor, sobe);
  }
});

test("lerProva: sem campo à vista (nada a receber, sem forma ou «não recebi»), o que foi digitado não sobe nem erra", () => {
  const nada = lerCom({ aReceber: "0.00", valor: "999" });
  assert.deepEqual([nada.receber, nada.mostraValor, nada.erroValor, nada.pronto, nada.dados.forma, nada.dados.valor], [false, false, undefined, true, undefined, undefined]);
  const naoRecebi = lerCom({ forma: "nao_recebi", valor: "999" });
  assert.deepEqual([naoRecebi.mostraValor, naoRecebi.erroValor, naoRecebi.pronto, naoRecebi.dados.forma, naoRecebi.dados.valor], [false, undefined, true, "nao_recebi", undefined]);
  const semForma = lerCom({ forma: "", valor: "999" });
  assert.deepEqual([semForma.mostraValor, semForma.erroValor, semForma.pronto, semForma.dados.valor], [false, undefined, false, undefined]);
});

test("lerProva: pronto pede nome e uma prova; a assinatura sozinha basta", () => {
  assert.equal(lerCom({ nome: "  " }).pronto, false);
  assert.equal(lerCom({ foto: null }).pronto, false);
  const assinada = lerCom({ foto: null, assinatura: "data:image/png;base64,yy" });
  assert.equal(assinada.pronto, true);
  assert.deepEqual([assinada.dados.foto, assinada.dados.assinatura], [undefined, "data:image/png;base64,yy"]);
});
