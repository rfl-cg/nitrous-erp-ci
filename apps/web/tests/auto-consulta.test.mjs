import assert from "node:assert/strict";
import test from "node:test";
import { BLOCO_ENDERECO, cepCompleto, cepSaiu, cnpjCompleto, criarAutoConsulta, criarEscritor, documentoSaiu, preencher, preencherCEP, separarCNPJs } from "../src/lib/auto-consulta.ts";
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

/* ---------- desfazer exatamente o que foi preenchido (revisão do CNPJ-62) ---------- */

/** Formulário de mentira com o seu escritor. */
function formulario(inicial = {}) {
  const f = { nome: "", cep: "", logradouro: "", numero: "", cidade: "", uf: "", ie: "", ...inicial };
  return { f, e: criarEscritor(() => f, (m) => Object.assign(f, m)) };
}
const DA_RECEITA = { nome: "Empresa A", cep: "40020000", logradouro: "Rua A", numero: "1", cidade: "Salvador", uf: "BA" };

test("o número saiu: campo vazio ou outro documento inteiro, não o fim apagado", () => {
  assert.equal(documentoSaiu(A, ""), true);
  assert.equal(documentoSaiu(A, B), true);
  assert.equal(documentoSaiu(A, "529.982.247-25"), true); // um CPF
  assert.equal(documentoSaiu(A, A.slice(0, 11)), false);
  assert.equal(documentoSaiu(A, A.slice(0, 13)), false);
  assert.equal(documentoSaiu(A, "11.222.333/0001-81"), false);
  assert.equal(cepSaiu("40020000", ""), true);
  assert.equal(cepSaiu("40020000", "44001-000"), true);
  assert.equal(cepSaiu("40020000", "4002"), false);
  assert.equal(cepSaiu("40020000", "40020-000"), false);
});

test("aoSair avisa quando o número que preencheu sai, mesmo antes de o novo ser achado", async () => {
  const { pedidos, buscar } = presa();
  const saidas = [];
  const c = criarAutoConsulta({ completo: cnpjCompleto, saiu: documentoSaiu, buscar, aoSair: (_campo, de) => saidas.push(de) });
  c.digitou(A);
  pedidos[0].ok("a");
  await andar();
  c.digitou(A.slice(0, 13));
  c.digitou(A);
  assert.deepEqual(saidas, []);
  c.digitou(B);
  assert.deepEqual(saidas, [A]);
  pedidos[1].falha(new Error("404"));
  await andar();
  c.digitou("");
  assert.deepEqual(saidas, [A]); // o B não preencheu nada
});

test("assumir: o documento do cadastro não se consulta, e trocá-lo avisa", () => {
  const { pedidos, buscar } = presa();
  const saidas = [];
  const c = criarAutoConsulta({ completo: cnpjCompleto, saiu: documentoSaiu, buscar, aoSair: (_c, de) => saidas.push(de) });
  c.assumir("11.222.333/0001-81");
  c.digitou(A.slice(0, 13));
  c.digitou(A);
  assert.equal(pedidos.length, 0);
  assert.deepEqual(saidas, []);
  c.digitou(B);
  assert.deepEqual(saidas, [A]);
  assert.equal(pedidos.length, 1);
});

test("resposta lenta de um número já trocado não preenche; voltar a ele antes da resposta vale", async () => {
  const { pedidos, buscar } = presa();
  const achados = [];
  const c = criarAutoConsulta({ completo: cnpjCompleto, saiu: documentoSaiu, buscar, aoAchar: (d) => achados.push(d) });
  c.digitou(A);
  c.digitou(B);
  c.digitou(A);
  assert.equal(pedidos.length, 2);
  assert.equal(c.estado(A).fase, "buscando");
  pedidos[1].ok("b");
  await andar();
  assert.deepEqual(achados, []);
  pedidos[0].ok("a");
  await andar();
  assert.deepEqual(achados, ["a"]);
});

test("escritor: desfaz só o que escreveu e ninguém mexeu", () => {
  const { f, e } = formulario({ numero: "99" });
  e.preencher(DA_RECEITA);
  assert.equal(f.nome, "Empresa A");
  f.nome = "Nome que eu escrevi";
  e.desfazer("documento");
  assert.deepEqual(f, { nome: "Nome que eu escrevi", cep: "", logradouro: "", numero: "99", cidade: "", uf: "", ie: "" });
});

test("escritor: o que veio do cadastro sai com o documento; o padrão volta", () => {
  const { f, e } = formulario({ nome: "Cliente", ie: "123", indicador: 1 });
  e.assumir({ nome: "Cliente", ie: "123", indicador: 1 });
  e.desfazer("documento", { indicador: 9 });
  assert.equal(f.nome, "");
  assert.equal(f.ie, "");
  assert.equal(f.indicador, 9);
});

test("escritor: CEP e documento se desfazem cada um pelo seu número", () => {
  const { f, e } = formulario();
  e.preencher(DA_RECEITA);
  e.preencherCEP({ cep: "44001000", logradouro: "Avenida B", cidade: "Feira de Santana", uf: "BA" });
  assert.equal(f.logradouro, "Avenida B");
  e.desfazer("documento"); // o endereço agora é do CEP
  assert.equal(f.nome, "");
  assert.equal(f.logradouro, "Avenida B");
  e.desfazer("cep");
  assert.equal(f.logradouro, "");
});

test("escritor: CEP novo que não se acha tira o endereço que era de outro CEP", () => {
  const { f, e } = formulario();
  e.preencher(DA_RECEITA);
  f.numero = "7";
  f.cep = "99999999";
  e.cepFalhou("99999999");
  assert.equal(f.logradouro, "");
  assert.equal(f.cidade, "");
  assert.equal(f.numero, "7");
  assert.equal(f.nome, "Empresa A");
});

test("escritor: «Buscar dados» troca o gravado só naquela vez", () => {
  const { f, e } = formulario({ nome: "Gravada" });
  e.preencher({ nome: "Empresa A" });
  assert.equal(f.nome, "Gravada");
  e.preencher({ nome: "Empresa A" }, [], undefined, { nome: "Gravada" });
  assert.equal(f.nome, "Empresa A");
  e.desfazer("documento", { nome: "Gravada" });
  assert.equal(f.nome, "Gravada");
});

test("escritor: o campo que a consulta apagou volta ao gravado no desfazer", () => {
  const salvo = { logradouro: "Rua Gravada", complemento: "Sala 2" };
  const { f, e } = formulario({ ...salvo, complemento: "Sala 2" });
  e.preencher({ logradouro: "Rua A", complemento: "" }, [], undefined, salvo); // «Buscar dados»: a Receita não manda complemento
  assert.equal(f.complemento, "");
  e.desfazer("documento", salvo);
  assert.deepEqual([f.logradouro, f.complemento], ["Rua Gravada", "Sala 2"]);
});

test("escritor: CEP que não se acha devolve o gravado, que um CEP achado ainda troca", () => {
  const salvo = { cep: "44001000", logradouro: "Rua Gravada", numero: "7", cidade: "Feira de Santana", uf: "BA" };
  const { f, e } = formulario({ ...salvo });
  e.preencher(DA_RECEITA, [], undefined, salvo);
  f.cep = "69999999";
  e.cepFalhou("69999999", salvo);
  assert.deepEqual([f.cep, f.logradouro, f.cidade], ["69999999", "Rua Gravada", "Feira de Santana"]);
  f.cep = "40030000";
  e.preencherCEP({ logradouro: "Avenida C", cidade: "Salvador", uf: "BA" });
  assert.equal(f.logradouro, "Avenida C");
});

test("escritor: CEP que não se acha depois de outro CEP achado também devolve o gravado, menos o que a pessoa apagou", () => {
  const salvo = { cep: "44001000", logradouro: "Rua Gravada", numero: "7", cidade: "Feira de Santana", uf: "BA" };
  const { f, e } = formulario({ ...salvo });
  e.preencher(DA_RECEITA, [], undefined, salvo);
  e.preencherCEP({ logradouro: "Avenida B", cidade: "Salvador", uf: "BA" });
  f.cidade = ""; // a pessoa apagou
  e.desfazer("cep");
  f.cep = "69999999";
  e.cepFalhou("69999999", salvo);
  assert.deepEqual([f.logradouro, f.cidade], ["Rua Gravada", ""]);
});

test("escritor: o cadastro que saiu não volta sob outro documento; o que volta é retomado", () => {
  const { f, e } = formulario({ nome: "Cliente", cep: "44001000", logradouro: "Rua do Cadastro" });
  e.assumir({ nome: "Cliente", cep: "44001000", logradouro: "Rua do Cadastro" });
  e.desfazer("documento");
  e.preencher(DA_RECEITA);
  f.cep = "99999999";
  e.cepFalhou("99999999");
  assert.equal(f.logradouro, "");
  e.desfazer("documento");
  f.cep = "";
  e.retomar({ nome: "Cliente", cep: "44001000", logradouro: "Rua do Cadastro" }, [BLOCO_ENDERECO]);
  assert.deepEqual([f.nome, f.cep, f.logradouro], ["Cliente", "44001000", "Rua do Cadastro"]);
  f.cep = "69999999";
  e.cepFalhou("69999999");
  assert.equal(f.logradouro, "Rua do Cadastro");
});

test("preencher: cidade ou UF já digitadas seguram o bloco do endereço", () => {
  const { mudancas } = preencher({ cidade: "Ilhéus", uf: "" }, DA_RECEITA, {}, [BLOCO_ENDERECO]);
  assert.deepEqual(Object.keys(mudancas), ["nome"]);
  // a mesma cidade sem acento não é «outra cidade»
  const mesma = preencher({ cidade: "salvador" }, DA_RECEITA, {}, [BLOCO_ENDERECO]);
  assert.equal(mesma.mudancas.logradouro, "Rua A");
});

test("assumir vale mais que a resposta guardada: o mesmo número redigitado não sobrescreve o cadastro", async () => {
  const { pedidos, buscar } = presa();
  const achados = [];
  const c = criarAutoConsulta({ completo: cnpjCompleto, saiu: documentoSaiu, buscar, aoAchar: (d) => achados.push(d) });
  c.digitou(A); // consultado à mão antes de escolher o cadastro
  pedidos[0].ok("receita");
  await andar();
  c.esquecer();
  c.assumir(A);
  c.digitou(A.slice(0, 13));
  c.digitou(A);
  assert.deepEqual(achados, ["receita"]);
  assert.equal(pedidos.length, 1);
});

test("soltar: a linha removida leva o que o escritor guardava dela; a razão social continua desfazível", () => {
  const { f, e } = formulario({ razao_social: "", cidade: "", uf: "" });
  e.preencher({ razao_social: "Empresa A", cidade: "Salvador", uf: "BA" });
  // o endereço seguinte sobe para o lugar do removido, com a mesma cidade
  e.soltar(BLOCO_ENDERECO.campos);
  e.desfazer("documento", { cidade: "Feira de Santana" });
  assert.equal(f.cidade, "Salvador");
  assert.equal(f.uf, "BA");
  assert.equal(f.razao_social, "");
});
