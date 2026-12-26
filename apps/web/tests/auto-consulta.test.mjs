import assert from "node:assert/strict";
import test from "node:test";
import { BLOCO_ENDERECO, cepCompleto, cnpjCompleto, criarAutoConsulta, preencher, preencherCEP, separarCNPJs } from "../src/lib/auto-consulta.ts";
import { comCodigoDaCidade } from "../src/lib/consulta-cep-mapa.ts";
import { caberNoCadastro, dadosDaReceita, enderecoEmLinha } from "../src/lib/consulta-cnpj-mapa.ts";

// CNPJ-62: o campo que se consulta sozinho. CNPJs e endereços de teste.
const A = "11222333000181";
const B = "11444777000161";
const ALFA = "12ABC34501DE35";

/** Consulta de mentira: cada pedido fica preso até o teste responder. */
function presa() {
  const pedidos = [];
  const buscar = (chave) => new Promise((ok, falha) => pedidos.push({ chave, ok, falha }));
  return { pedidos, buscar };
}
const andar = () => new Promise((ok) => setImmediate(ok));

test("completo: só com os 14 caracteres certos (numérico ou alfanumérico) e com os 8 do CEP", () => {
  assert.equal(cnpjCompleto("11.222.333/0001-81"), A);
  assert.equal(cnpjCompleto("12.abc.345/01de-35"), ALFA);
  assert.equal(cnpjCompleto("11.222.333/0001-8"), null);
  assert.equal(cnpjCompleto("11.222.333/0001-82"), null);
  assert.equal(cnpjCompleto("52998224725"), null); // CPF não é CNPJ
  assert.equal(cepCompleto("40020-000"), "40020000");
  assert.equal(cepCompleto("4002-000"), null);
});

test("consulta uma vez quando completa e não repete o mesmo número", async () => {
  const { pedidos, buscar } = presa();
  const achados = [];
  const c = criarAutoConsulta({ completo: cnpjCompleto, buscar, aoAchar: (d) => achados.push(d) });
  c.digitou(A.slice(0, 13));
  assert.equal(pedidos.length, 0);
  c.digitou(A);
  c.digitou("11.222.333/0001-81"); // a máscara do mesmo número
  assert.equal(pedidos.length, 1);
  assert.equal(c.estado(A).fase, "buscando");
  pedidos[0].ok("empresa A");
  await andar();
  assert.deepEqual(achados, ["empresa A"]);
  assert.equal(c.estado(A).fase, "achou");
  // apagou um caractere e voltou: usa a resposta guardada
  c.digitou(A.slice(0, 13));
  assert.equal(c.estado(A.slice(0, 13)).fase, "ocioso");
  c.digitou(A);
  assert.equal(pedidos.length, 1);
  assert.equal(achados.length, 2);
  // «Buscar de novo» consulta mesmo assim
  assert.equal(c.consultar(A), true);
  assert.equal(pedidos.length, 2);
  assert.equal(c.consultar("123"), false);
});

test("resposta superada é ignorada, e cada campo tem a sua ordem", async () => {
  const { pedidos, buscar } = presa();
  const achados = [];
  const c = criarAutoConsulta({ completo: cnpjCompleto, buscar, aoAchar: (d, _chave, campo) => achados.push([campo, d]) });
  c.digitou(A, "0");
  c.digitou(B, "1"); // o segundo campo não derruba o primeiro
  c.digitou(ALFA, "0"); // o primeiro campo trocou de número
  pedidos[0].ok("velha");
  pedidos[2].ok("nova");
  pedidos[1].ok("do outro campo");
  await andar();
  assert.deepEqual(achados, [["0", "nova"], ["1", "do outro campo"]]);
});

test("falha fica no estado; campo esquecido não recebe resposta; o CNPJ do registro aberto não se consulta", async () => {
  const { pedidos, buscar } = presa();
  const falhas = [];
  const c = criarAutoConsulta({ completo: cnpjCompleto, buscar, aoFalhar: (e) => falhas.push(e), conhecido: () => "11.222.333/0001-81" });
  c.digitou(A);
  assert.equal(pedidos.length, 0);
  c.digitou(B);
  pedidos[0].falha("fora do ar");
  await andar();
  assert.deepEqual(falhas, ["fora do ar"]);
  assert.deepEqual(c.estado(B), { fase: "falha", erro: "fora do ar" });
  c.consultar(B);
  c.esquecer();
  pedidos[1].falha("tarde demais");
  await andar();
  assert.equal(falhas.length, 1);
  assert.equal(c.estado(B).fase, "ocioso");
});

test("preencher: nunca escreve por cima do digitado; troca o que veio da consulta anterior", () => {
  const um = preencher({ nome: "", email: "meu@nitrous.test" }, { nome: "Empresa A", email: "a@nitrous.test", fantasia: "A" });
  assert.deepEqual(um.mudancas, { nome: "Empresa A", fantasia: "A" });
  // outro CNPJ: o que era da consulta troca (ou sai, se a nova não traz); o que a pessoa mexeu fica
  const dois = preencher({ nome: "Empresa A", fantasia: "Apelido meu", email: "meu@nitrous.test" }, { nome: "Empresa B", fantasia: "B" }, um.anterior);
  assert.deepEqual(dois.mudancas, { nome: "Empresa B" });
  const tres = preencher({ nome: "Empresa B" }, {}, dois.anterior);
  assert.deepEqual(tres.mudancas, { nome: "" });
});

test("preencher: endereço digitado em outro lugar segura o bloco inteiro", () => {
  const p = preencher({ logradouro: "Rua que eu escrevi", numero: "", cidade: "" }, { logradouro: "Rua da Receita", numero: "10", cidade: "Salvador" }, {}, [BLOCO_ENDERECO]);
  assert.deepEqual(p.mudancas, {});
});

test("CEP: rua nova leva junto o número antigo; na mesma rua ele fica; razão social não é do CEP", () => {
  const anterior = { razao_social: "Empresa A", logradouro: "Rua X", numero: "10", bairro: "Centro", cidade: "Salvador", uf: "BA" };
  const atual = { razao_social: "Empresa A", logradouro: "Rua X", numero: "10", complemento: "", bairro: "Centro", cidade: "Salvador", uf: "BA" };
  const mesma = preencherCEP(atual, { logradouro: "Rua X", bairro: "Centro", cidade: "Salvador", uf: "BA" }, anterior);
  assert.equal("numero" in mesma.mudancas, false);
  assert.equal("razao_social" in mesma.mudancas, false);
  const outra = preencherCEP(atual, { logradouro: "Rua Y", bairro: "Barra", cidade: "Salvador", uf: "BA", codigo_ibge: "2927408" }, anterior);
  assert.equal(outra.mudancas.logradouro, "Rua Y");
  assert.equal(outra.mudancas.numero, "");
  assert.equal("razao_social" in outra.mudancas, false);
  assert.equal("codigo_ibge" in outra.mudancas, false, "o formulário não tem esse campo");
});

test("código do município acompanha a cidade", () => {
  const atual = { cidade: "Salvador", uf: "BA", codigo_municipio: "2927408" };
  assert.deepEqual(comCodigoDaCidade(atual, { cidade: "salvador" }, ""), { cidade: "salvador" });
  assert.deepEqual(comCodigoDaCidade(atual, { cidade: "Feira de Santana" }, "2910800"), { cidade: "Feira de Santana", codigo_municipio: "2910800" });
  assert.deepEqual(comCodigoDaCidade(atual, { bairro: "Centro" }, "2910800"), { bairro: "Centro" });
});

test("colagem de vários CNPJs: por linha, vírgula ou espaço, sem repetir, com o errado à mostra", () => {
  assert.deepEqual(separarCNPJs(`11.222.333/0001-81\n11.444.777/0001-61; ${ALFA}, 11.222.333/0001-81`), [A, B, ALFA]);
  assert.deepEqual(separarCNPJs("11.222.333/0001-81 11.222.333/0001-99"), [A, "11.222.333/0001-99"]);
  assert.deepEqual(separarCNPJs("11.222.333/0001-81"), []); // um só: colagem normal
  assert.deepEqual(separarCNPJs("Loja do Centro de Salvador"), []);
});

test("dados da Receita para uma loja nova: nomes capitalizados, telefone com máscara e tetos do cadastro", () => {
  const d = dadosDaReceita({ cnpj: A, razao_social: "EMPRESA DE TESTE LTDA", nome_fantasia: "", email: "a@nitrous.test", telefone: "1133334444", cnae: "4781400", situacao: "ATIVA", endereco: { cep: "40020000", logradouro: "RUA DE TESTE", numero: "10", complemento: "", bairro: "CENTRO", cidade: "Salvador", uf: "BA", codigo_ibge: "2927408" } });
  assert.equal(d.fantasia, "Empresa De Teste Ltda");
  assert.equal(d.logradouro, "Rua De Teste");
  assert.equal(d.telefone, "(11) 3333-4444");
  assert.equal("codigo_municipio" in d, false);
  assert.equal(enderecoEmLinha(d), "Rua De Teste, 10 · Centro · Salvador/BA · 40020-000");
  assert.equal(caberNoCadastro({ numero: "1".repeat(30) }).numero.length, 20);
});
