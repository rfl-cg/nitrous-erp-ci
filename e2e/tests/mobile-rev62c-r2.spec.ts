import { expect, test, type Page } from "@playwright/test";
import { cadastrarEmpresa, clienteApi, emailUnico, SENHA } from "./helpers/empresa";
import { aplicarTema, semRolagemLateral } from "./helpers/layout";
import { respostaProblema } from "./helpers/falhar-rota";
import { contextoDoPerfil } from "./helpers/perfil";

// Sonda do revisor do CNPJ-62, 2ª rodada (não é para entrar no produto). CNPJs fictícios; consultas simuladas. Só registra e compara.
const A = "50200200000166";
const B = "50200300000192";
const FORA = "50200600000171";
const CEP_FORA = "69999999";
const NOMES: Record<string, string> = { [A]: "NORTE", [B]: "SUL" };
const receita = (cnpj: string) => ({
  cnpj, razao_social: `FILIAL ${NOMES[cnpj]} DE TESTE LTDA`, nome_fantasia: `LOJA ${NOMES[cnpj]}`, situacao: "ATIVA", cnae: "4761003", email: "", telefone: "",
  endereco: { cep: "40020000", logradouro: "RUA DA ALFANDEGA", numero: "120", complemento: "", bairro: "COMERCIO", cidade: "Salvador", uf: "BA", codigo_ibge: "2927408" },
});

async function abrir(browser: any, chave: string) {
  const info = test.info();
  const ctx = await contextoDoPerfil(browser, info, { desktop: true, reducedMotion: "reduce" });
  const presas: (() => void)[] = [];
  const estado = { segurarA: false };
  await ctx.route("**/v1/consultas/cnpj/*", async (r) => {
    const cnpj = new URL(r.request().url()).pathname.split("/").pop()!;
    if (cnpj === A && estado.segurarA) await new Promise<void>((ok) => presas.push(ok));
    if (!NOMES[cnpj]) return r.fulfill(respostaProblema(404, "Não encontrado", { type: null, detail: "Cadastro não encontrado." }));
    return r.fulfill({ json: receita(cnpj) });
  });
  await ctx.route("**/v1/consultas/cep/*", (r) => {
    const cep = new URL(r.request().url()).pathname.split("/").pop()!;
    if (cep === CEP_FORA) return r.fulfill(respostaProblema(404, "Não encontrado", { type: null, detail: "CEP não encontrado." }));
    return r.fulfill({ json: { cep, logradouro: "Avenida do CEP", complemento: "", bairro: "Centro", cidade: "Feira de Santana", uf: "BA", codigo_ibge: "2910800" } });
  });
  const page = await ctx.newPage();
  const email = emailUnico(chave, info);
  await cadastrarEmpresa(page, "Sonda " + chave, email, { nome: "Admin Sonda" });
  const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  const h = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const api = clienteApi(page.request, h);
  const ler = (rota: string): Promise<any> => api.chamar("GET", "/" + rota);
  const criar = (rota: string, data: object): Promise<any> => api.chamar("POST", "/" + rota, data);
  return { page, ctx, ler, criar, presas, estado, h };
}
const campo = (page: Page, nome: string) => page.getByRole("textbox", { name: nome, exact: true }).first();
const cidadeDe = (page: Page) => page.getByRole("combobox", { name: "Cidade", exact: true }).first();
const lerCliente = async (page: Page) =>
  JSON.stringify({
    razao: await campo(page, "Razão social").inputValue(), nome: await page.getByTestId("nome").inputValue(), rua: await campo(page, "Logradouro").inputValue(),
    num: await campo(page, "Número").inputValue(), compl: await campo(page, "Complemento").inputValue(), bairro: await campo(page, "Bairro").inputValue(), cidade: await cidadeDe(page).inputValue(),
  });
const resumo = (p: any) => JSON.stringify({ razao: p.razao_social, nome: p.nome, doc: p.documento, end: (p.enderecos ?? []).map((e: any) => [e.cep, e.logradouro, e.numero, e.complemento, e.bairro, e.cidade, e.uf]) });
const gravado = { tipo_pessoa: "PJ", nome: "Cliente Gravado", razao_social: "Cliente Gravado Ltda", documento: A, enderecos: [{ principal: true, cep: "44001000", logradouro: "Rua do Cadastro", numero: "7", complemento: "Sala 2", bairro: "Ponto Central", cidade: "Feira de Santana", uf: "BA" }] };

async function salvar(page: Page) {
  const resposta = page.waitForResponse((r) => r.request().method() === "PUT" && /\/v1\/clientes\//.test(r.url()));
  await page.getByRole("button", { name: /^Salvar/ }).first().click();
  return (await resposta).status();
}

test("R1 editado fica e o resto troca; respostas fora de ordem", async ({ browser }) => {
  const { page, presas, estado } = await abrir(browser, "r1");
  await page.goto("/cadastros/clientes/novo?completo=1");
  const doc = page.getByTestId("documento");
  await doc.fill(A);
  await expect(campo(page, "Razão social")).toHaveValue("FILIAL NORTE DE TESTE LTDA");
  await campo(page, "Complemento").fill("Fundos");
  await page.getByTestId("nome").fill("Meu Apelido");
  await doc.fill(B);
  await expect(campo(page, "Razão social")).toHaveValue("FILIAL SUL DE TESTE LTDA");
  console.log("R1 depois de B", await lerCliente(page));
  await expect.soft(campo(page, "Complemento")).toHaveValue("Fundos");
  await expect.soft(page.getByTestId("nome")).toHaveValue("Meu Apelido");
  await doc.fill(FORA);
  await expect(page.getByTestId("cnpj-status")).toContainText("não encontrado");
  console.log("R1 depois de não achado", await lerCliente(page));
  await expect.soft(campo(page, "Razão social")).toHaveValue("");

  await page.goto("/cadastros/clientes/novo?completo=1");
  estado.segurarA = true;
  await doc.fill(A);
  await expect.poll(() => presas.length).toBe(1);
  await doc.fill(B);
  await expect(campo(page, "Razão social")).toHaveValue("FILIAL SUL DE TESTE LTDA");
  estado.segurarA = false;
  const chegou = page.waitForResponse((r) => r.url().includes("/consultas/cnpj/" + A));
  presas.splice(0).forEach((s) => s());
  await chegou;
  await expect(campo(page, "Razão social")).toHaveValue("FILIAL SUL DE TESTE LTDA");
  console.log("R1 fora de ordem", await lerCliente(page));
});

test("R2 cliente gravado sem «Buscar dados»: trocar, voltar, apagar e salvar não mexe em nada", async ({ browser }) => {
  const { page, ler, criar } = await abrir(browser, "r2");
  const c = await criar("clientes", gravado);
  const antes = resumo(await ler("clientes/" + c.id));
  await page.goto(`/cadastros/clientes/${c.id}/editar`);
  const doc = page.getByTestId("documento");
  await expect(campo(page, "Razão social")).toHaveValue("Cliente Gravado Ltda");
  for (const v of [B, FORA, "", A]) {
    await doc.fill(v);
    if (v === B) await expect(page.getByTestId("cnpj-status")).toContainText("foram mantidos");
  }
  console.log("R2 status", await salvar(page));
  const depois = resumo(await ler("clientes/" + c.id));
  console.log("R2 antes ", antes);
  console.log("R2 depois", depois);
  expect.soft(depois).toBe(antes);
});

test("R3 cliente gravado: «Buscar dados» e desfazer devolve o que estava salvo", async ({ browser }) => {
  const { page, ler, criar } = await abrir(browser, "r3");
  const c = await criar("clientes", gravado);
  await page.goto(`/cadastros/clientes/${c.id}/editar`);
  const doc = page.getByTestId("documento");
  await expect(campo(page, "Razão social")).toHaveValue("Cliente Gravado Ltda");
  await page.getByTestId("buscar-cnpj").click();
  await expect(campo(page, "Razão social")).toHaveValue("FILIAL NORTE DE TESTE LTDA");
  console.log("R3 depois de Buscar dados", await lerCliente(page));
  await doc.fill("");
  await expect(campo(page, "Razão social")).toHaveValue("Cliente Gravado Ltda");
  console.log("R3 depois de desfazer", await lerCliente(page));
  await expect.soft(campo(page, "Complemento")).toHaveValue("Sala 2");
  await doc.fill(A);
  console.log("R3 status", await salvar(page));
  console.log("R3 gravado", resumo(await ler("clientes/" + c.id)));
});

test("R4 cliente gravado: «Buscar dados» e depois um CEP que não se acha", async ({ browser }) => {
  const { page, criar } = await abrir(browser, "r4");
  const c = await criar("clientes", gravado);
  await page.goto(`/cadastros/clientes/${c.id}/editar`);
  await expect(campo(page, "Razão social")).toHaveValue("Cliente Gravado Ltda");
  await page.getByTestId("buscar-cnpj").click();
  await expect(campo(page, "Razão social")).toHaveValue("FILIAL NORTE DE TESTE LTDA");
  const falhou = page.waitForResponse((r) => r.url().includes("/consultas/cep/" + CEP_FORA));
  await campo(page, "CEP").fill(CEP_FORA);
  await falhou;
  await expect.poll(async () => campo(page, "Logradouro").inputValue()).toBe("");
  console.log("R4 depois do CEP não achado", await lerCliente(page));
});

test("R5 Dados da empresa: desfazer volta ao salvo; salvar não perde nada", async ({ browser }) => {
  const { page, ler, h } = await abrir(browser, "r5");
  const lojas = await ler("lojas/gestao");
  const loja = lojas[0].id;
  const atual = await ler(`lojas/${loja}/empresa`);
  const salvo = { ...atual, tipo_pessoa: "PJ", cnpj: A, razao_social: "Empresa Gravada Ltda", fantasia: "Gravada", cnae: "4712100", cep: "44001000", logradouro: "Rua Gravada", numero: "7", complemento: "Sala 2", bairro: "Ponto Central", cidade: "Feira de Santana", uf: "BA", codigo_municipio: "2910800" };
  const put = await page.request.put(`/v1/lojas/${loja}/empresa`, { headers: h, data: salvo });
  expect(put.ok(), await put.text()).toBeTruthy();
  const chaves = ["cnpj", "razao_social", "fantasia", "cnae", "cep", "logradouro", "numero", "complemento", "bairro", "cidade", "uf", "codigo_municipio"];
  const pegar = (o: any) => JSON.stringify(chaves.map((k) => o[k]));
  const antes = pegar(await ler(`lojas/${loja}/empresa`));
  await page.goto("/configuracoes/empresa");
  const cnpj = page.getByLabel("CNPJ", { exact: true }).first();
  await expect(campo(page, "Razão social")).toHaveValue("Empresa Gravada Ltda");
  const tela = async () => JSON.stringify([await cnpj.inputValue(), await campo(page, "Razão social").inputValue(), await campo(page, "Nome fantasia").inputValue(), await campo(page, "Logradouro").inputValue(), await campo(page, "Número").inputValue(), await campo(page, "Complemento").inputValue()]);
  for (const v of [B, FORA, "", A]) await cnpj.fill(v);
  console.log("R5 sem Consultar", await tela());
  await page.getByRole("button", { name: "Consultar CNPJ" }).click();
  await expect(campo(page, "Razão social")).toHaveValue("FILIAL NORTE DE TESTE LTDA");
  console.log("R5 depois de Consultar", await tela());
  await cnpj.fill("");
  await expect(campo(page, "Razão social")).toHaveValue("Empresa Gravada Ltda");
  console.log("R5 depois de desfazer", await tela());
  await cnpj.fill(A);
  const resposta = page.waitForResponse((r) => r.request().method() === "PUT" && r.url().includes("/empresa"));
  await page.getByRole("button", { name: "Atualizar", exact: true }).click();
  console.log("R5 status", (await resposta).status());
  const depois = pegar(await ler(`lojas/${loja}/empresa`));
  console.log("R5 antes ", antes);
  console.log("R5 depois", depois);
  expect.soft(depois).toBe(antes);
});

test("R6 Configurar (empresa já gravada): apagar o CNPJ e redigitar o mesmo não troca o salvo", async ({ browser }) => {
  const { page, ler, h } = await abrir(browser, "r6");
  const loja = (await ler("lojas/gestao"))[0].id;
  const atual = await ler(`lojas/${loja}/empresa`);
  const salvo = { ...atual, tipo_pessoa: "PJ", cnpj: A, razao_social: "Empresa Gravada Ltda", fantasia: "Gravada", cnae: "4712100", cep: "44001000", logradouro: "Rua Gravada", numero: "7", complemento: "Sala 2", bairro: "Ponto Central", cidade: "Feira de Santana", uf: "BA", codigo_municipio: "2910800" };
  const put = await page.request.put(`/v1/lojas/${loja}/empresa`, { headers: h, data: salvo });
  expect(put.ok(), await put.text()).toBeTruthy();
  await page.goto("/configurar?passo=cnpj");
  const cnpj = page.getByTestId("cfg-cnpj");
  await expect(page.getByTestId("cfg-auto-0")).toHaveText("Empresa Gravada Ltda");
  await cnpj.press("End");
  await cnpj.press("Backspace");
  await cnpj.press(A.slice(-1));
  console.log("R6 último dígito redigitado", await page.getByTestId("cfg-auto").innerText());
  await cnpj.fill("");
  await cnpj.fill(A);
  await expect(page.getByTestId("cfg-auto-0")).toBeVisible();
  console.log("R6 apagado e redigitado", (await page.getByTestId("cfg-auto").innerText()).replace(/\n+/g, " | "));
  await expect.soft(page.getByTestId("cfg-auto-0")).toHaveText("Empresa Gravada Ltda");
  const resposta = page.waitForResponse((r) => r.request().method() === "PUT" && r.url().includes("/empresa") && !r.url().includes("primeiro"));
  await page.getByTestId("cfg-continuar").click();
  await resposta;
  const d = await ler(`lojas/${loja}/empresa`);
  console.log("R6 gravado", JSON.stringify([d.razao_social, d.fantasia, d.logradouro, d.numero, d.complemento, d.bairro, d.cidade]));
  expect.soft(d.complemento).toBe("Sala 2");
});

test("R7 telas: medidas e imagens", async ({ browser }, info) => {
  const { page, criar } = await abrir(browser, "r7");
  const largura = page.viewportSize()!.width;
  const foto = async (nome: string) => {
    for (const tema of ["light", "dark"] as const) {
      await aplicarTema(page, tema);
      await info.attach(`${info.project.name}-${largura}-${tema}-${nome}`, { body: await page.screenshot(), contentType: "image/png" });
    }
  };
  // registra se há rolagem lateral, sem parar o teste
  const lateral = () => semRolagemLateral(page).then(() => "não", (e: Error) => e.message.split("\n")[0]);
  await page.goto("/cadastros/clientes/novo?completo=1");
  const doc = page.getByTestId("documento");
  await doc.fill(A);
  await expect(campo(page, "Razão social")).toHaveValue("FILIAL NORTE DE TESTE LTDA");
  const m = await doc.evaluate((el: HTMLInputElement) => ({ visivel: el.clientWidth, texto: el.scrollWidth, fonte: getComputedStyle(el).fontSize, valor: el.value, botao: (el.nextElementSibling as HTMLElement | null)?.getBoundingClientRect().width }));
  console.log("R7 campo CNPJ", largura, JSON.stringify(m), "rolagem lateral", await lateral());
  await doc.scrollIntoViewIfNeeded();
  await foto("cliente");

  await criar("clientes", { tipo_pessoa: "PJ", nome: "Outro", razao_social: "Outro Ltda" });
  await page.goto("/configuracoes/lojas");
  await page.getByRole("button", { name: "Nova loja", exact: true }).click();
  const janela = page.getByRole("dialog", { name: "Nova loja" });
  const cnpj = janela.getByLabel("CNPJ", { exact: true });
  await cnpj.evaluate((el, t) => {
    const dados = new DataTransfer();
    dados.setData("text", t);
    el.dispatchEvent(new ClipboardEvent("paste", { clipboardData: dados, bubbles: true, cancelable: true }));
  }, `${A}\n${B}\n${FORA}\n11111111111111`);
  await expect(janela.getByTestId("nl-item")).toHaveCount(4);
  await expect(janela.getByTestId("nl-item-nome")).toHaveCount(3);
  console.log("R7 lista", largura, "rolagem lateral", await lateral());
  await foto("lista");
  await page.keyboard.press("Escape");
  await expect(page.getByRole("dialog", { name: "Descartar a lista?" })).toBeVisible();
  await foto("descartar");

  await page.goto("/configurar?passo=lojas");
  await page.getByTestId("cfg-add-loja").click();
  await page.getByTestId("cfg-nova").getByLabel("CNPJ", { exact: true }).fill(B);
  await expect(page.getByTestId("cfg-nova-nome")).toHaveValue("Loja Sul");
  const b = await page.getByTestId("cfg-nova-salvar").boundingBox();
  const c = await page.getByTestId("cfg-continuar").boundingBox();
  console.log("R7 onboarding", largura, "altura", page.viewportSize()!.height, "adicionar", JSON.stringify(b), "continuar", JSON.stringify(c), "rolagem lateral", await lateral());
  await foto("onboarding");
  // reprova de propósito: o relatório (com as imagens) só sobe quando falha
  expect.soft("imagens").toBe("enviadas");
});
