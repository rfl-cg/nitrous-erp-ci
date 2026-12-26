import assert from "node:assert/strict";
import test from "node:test";
import { digitoGtin, eanValido, gtinValido } from "../src/lib/barcode.ts";
import { casarCodigo, extrairCodigo, nucleo } from "../src/lib/codigo-produto.ts";

// Node 24 tira os tipos do .ts sozinho; sem a web, sem a API.
const comDigito = (base) => base + digitoGtin(base);
const EAN = comDigito("789000010001"); // unidade
const ITF = comDigito("1" + "789000010001"); // caixa: indicador + 12 dígitos + verificador
const item = (id, codigo, codigo_barras = "", variacoes = []) => ({ id, codigo, codigo_barras, variacoes });

test("dígito verificador: EAN-13, EAN-8, UPC-A e ITF-14", () => {
  assert.equal(eanValido("7891000100103"), true);
  assert.equal(eanValido("7891000100104"), false);
  assert.equal(gtinValido("96385074"), true); // EAN-8
  assert.equal(gtinValido("036000291452"), true); // UPC-A
  assert.equal(gtinValido(ITF), true);
  assert.equal(gtinValido(EAN.slice(0, 12) + ((Number(EAN[12]) + 1) % 10)), false);
  assert.equal(gtinValido("12345"), false);
});

test("exato: código de barras, código interno e variação", () => {
  const itens = [item("a", "BR-0011", EAN), item("b", "CAM-1", "", [{ codigo: "CAM-1-P", item_id: "b1" }])];
  assert.deepEqual(casarCodigo(EAN, itens).candidatos.map((c) => c.item.id), ["a"]);
  assert.equal(casarCodigo("br0011", itens).resultado, "unico"); // sem hífen e sem diferenciar maiúsculas
  const v = casarCodigo("CAM-1-P", itens);
  assert.equal(v.resultado, "unico");
  assert.equal(v.candidatos[0].variacao.item_id, "b1");
});

test("ITF-14 (caixa) acha a unidade pelo núcleo, e a unidade acha a caixa", () => {
  const unidade = [item("u", "SAB-1", EAN)];
  const r = casarCodigo(ITF, unidade);
  assert.equal(r.resultado, "unico");
  assert.equal(r.candidatos[0].via, "nucleo");
  assert.equal(nucleo(ITF), nucleo(EAN));
  assert.equal(casarCodigo(EAN, [item("c", "SAB-CX", ITF)]).candidatos[0].item.id, "c");
});

test("o núcleo não vale para o código interno (SKU de 10 dígitos, um dígito de diferença)", () => {
  const itens = [item("1", "1020140001"), item("2", "1020140002"), item("3", "1020140003")];
  assert.equal(casarCodigo("1020140002", itens).candidatos.map((c) => c.item.id).join(), "2");
  // um GTIN válido que só coincidiria com o interno depois de jogar o último dígito fora não casa
  const sku13 = [item("s", EAN.slice(0, 12))];
  assert.equal(casarCodigo(EAN, sku13).resultado, "nenhum");
});

test("mais de um produto com o mesmo código: pergunta qual (exato e núcleo)", () => {
  const dois = [item("a", "BR-0011", EAN), item("b", "BR-0111", EAN)];
  const r = casarCodigo(EAN, dois);
  assert.equal(r.resultado, "ambiguo");
  assert.deepEqual(r.candidatos.map((c) => c.item.id).sort(), ["a", "b"]);
  const porNucleo = casarCodigo(ITF, dois);
  assert.equal(porNucleo.resultado, "ambiguo");
});

test("dígito verificador errado: leitura inválida, não chuta", () => {
  const ruim = EAN.slice(0, 12) + ((Number(EAN[12]) + 3) % 10);
  const r = casarCodigo(ruim, [item("u", "SAB-1", EAN)]);
  assert.equal(r.resultado, "invalido");
  assert.equal(r.candidatos.length, 0);
  // mas um código interno de 13 dígitos igual ao lido ainda casa por exato
  assert.equal(casarCodigo(ruim, [item("x", ruim)]).resultado, "unico");
});

test("não achou, curto demais e vazio", () => {
  assert.equal(casarCodigo(comDigito("789111111111"), [item("u", "SAB-1", EAN)]).resultado, "nenhum");
  assert.equal(casarCodigo("   ", [item("u", "SAB-1", EAN)]).resultado, "nenhum");
});

test("QR com URL ou campos: extrai a maior sequência de 8 a 14 dígitos", () => {
  assert.equal(extrairCodigo(`https://loja.test/p?ean=${EAN}&x=1`), EAN);
  assert.equal(extrairCodigo(`SKU|abc|${ITF}`), ITF);
  assert.equal(extrairCodigo("BR-0011"), "BR-0011");
  assert.equal(casarCodigo(`https://loja.test/p?ean=${EAN}`, [item("u", "SAB-1", EAN)]).resultado, "unico");
});

test("OE-10: o código de uma embalagem traz o produto e a embalagem (a quantidade da caixa)", () => {
  const caixa = comDigito("178900001000");
  const fardo = "FARDO-06";
  const itens = [
    { ...item("a", "BR-0011", EAN), embalagens: [{ id: "e1", nome: "Caixa com 12", sigla: "CX12", fator: "12", codigo_barras: caixa }, { id: "e2", nome: "Fardo", sigla: "FD06", fator: "6", codigo_barras: fardo }] },
    item("b", "OUTRO", comDigito("789000020002")),
  ];
  const r = casarCodigo(caixa, itens);
  assert.equal(r.resultado, "unico");
  assert.equal(r.candidatos[0].item.id, "a");
  assert.equal(r.candidatos[0].embalagem.fator, "12");
  assert.equal(casarCodigo("fardo06", itens).candidatos[0].embalagem.sigla, "FD06"); // sem hífen e sem diferenciar maiúsculas
  // o código da unidade continua trazendo o produto sem embalagem
  assert.equal(casarCodigo(EAN, itens).candidatos[0].embalagem, undefined);
  // embalagem de variação
  const camisa = { ...item("c", "CAM", "", [{ codigo: "CAM-P", item_id: "c1", embalagens: [{ id: "e3", nome: "Pacote 3", sigla: "PC3", fator: "3", codigo_barras: "PAC-3" }] }]) };
  const v = casarCodigo("PAC-3", [camisa]);
  assert.equal(v.candidatos[0].variacao.item_id, "c1");
  assert.equal(v.candidatos[0].embalagem.fator, "3");
});
