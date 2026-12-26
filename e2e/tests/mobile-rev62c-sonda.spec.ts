import { expect, test, type Locator, type Page } from "@playwright/test";
import { cadastrarEmpresa, emailUnico, SENHA } from "./helpers/empresa";
import { respostaProblema } from "./helpers/falhar-rota";
import { contextoDoPerfil } from "./helpers/perfil";

// Sonda do revisor do CNPJ-62 (não é para entrar no produto). CNPJs fictícios e válidos; consultas simuladas.
const A = "50200200000166";
const B = "50200300000192";
const C = "50200400000119";
const D = "50200500000145";
const FORNEC = "50200700000106";
const FORA = "50200600000171";
const NOMES: Record<string, string> = { [A]: "NORTE", [B]: "SUL", [C]: "LESTE", [D]: "OESTE", [FORNEC]: "FORNECEDOR" };
const receita = (cnpj: string) => ({
  cnpj, razao_social: `FILIAL ${NOMES[cnpj]} DE TESTE LTDA`, nome_fantasia: `LOJA ${NOMES[cnpj]}`, situacao: "ATIVA", cnae: "4761003", email: "", telefone: "",
  endereco: { cep: "40020000", logradouro: "RUA DA ALFANDEGA", numero: "120", complemento: "", bairro: "COMERCIO", cidade: "Salvador", uf: "BA", codigo_ibge: "2927408" },
});
const colar = (campo: Locator, texto: string) =>
  campo.evaluate((el, t) => {
    const dados = new DataTransfer();
    dados.setData("text", t);
    el.dispatchEvent(new ClipboardEvent("paste", { clipboardData: dados, bubbles: true, cancelable: true }));
  }, texto);

async function abrir(browser: any, chave: string): Promise<{ page: Page; h: Record<string, string> }> {
  const info = test.info();
  const ctx = await contextoDoPerfil(browser, info, { desktop: true, reducedMotion: "reduce" });
  await ctx.route("**/v1/consultas/cnpj/*", (r) => {
    const cnpj = new URL(r.request().url()).pathname.split("/").pop()!;
    if (!NOMES[cnpj]) return r.fulfill(respostaProblema(404, "Não encontrado", { type: null, detail: "Cadastro não encontrado." }));
    return r.fulfill({ json: receita(cnpj) });
  });
  await ctx.route("**/v1/consultas/cep/*", async (r) => {
    await new Promise((ok) => setTimeout(ok, 2500)); // fonte lenta
    await r.fulfill({ json: { cep: "44001000", logradouro: "Avenida do CEP", complemento: "", bairro: "Centro", cidade: "Feira de Santana", uf: "BA", codigo_ibge: "2910800" } });
  });
  const page = await ctx.newPage();
  const email = emailUnico(chave, info);
  await cadastrarEmpresa(page, "Sonda " + chave, email, { nome: "Admin Sonda" });
  const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  const h = { Authorization: `Bearer ${(await login.json()).access_token}` };
  return { page, h };
}
const criar = async (page: Page, h: Record<string, string>, rota: string, data: object) => {
  const r = await page.request.post("/v1/" + rota, { headers: h, data });
  expect(r.ok(), await r.text()).toBeTruthy();
  return r.json();
};
const campo = (page: Page, nome: string) => page.getByRole("textbox", { name: nome, exact: true });

test("S1 NF-e: «Usar este cadastro» de fornecedor escolhe o fornecedor", async ({ browser }) => {
  const { page, h } = await abrir(browser, "s1");
  await criar(page, h, "fornecedores", { tipo_pessoa: "PJ", nome: "Fornecedor Sonda", razao_social: "Fornecedor Sonda Ltda", documento: FORNEC });
  const urls: string[] = [];
  page.on("response", (r) => { if (/\/v1\/fornecedor/.test(r.url())) urls.push(`${r.status()} ${new URL(r.url()).pathname}`); });
  await page.goto("/fiscal/nfe/novo");
  await campo(page, "CPF ou CNPJ do destinatário").fill(FORNEC);
  await expect(page.getByTestId("documento-duplicado")).toContainText("Já existe fornecedor");
  await page.getByRole("button", { name: "Usar este cadastro", exact: true }).click();
  await page.waitForTimeout(3000);
  console.log("S1 urls", JSON.stringify(urls));
  await expect(page.locator(".fis-dest-resumo")).toContainText("Fornecedor Sonda Ltda");
});

test("S2 Lojas: lista colada com uma que falha ao gravar mantém a janela com o motivo", async ({ browser }) => {
  const { page } = await abrir(browser, "s2");
  await page.goto("/configuracoes/lojas");
  let posts = 0;
  await page.route(/\/v1\/lojas$/, (r) => {
    if (r.request().method() !== "POST") return r.continue();
    posts++;
    return posts === 2 ? r.fulfill(respostaProblema(422, "Limite do plano", { detail: "Seu plano não permite mais lojas." })) : r.continue();
  });
  await page.getByRole("button", { name: "Nova loja", exact: true }).click();
  const janela = page.getByRole("dialog", { name: "Nova loja" });
  await colar(janela.getByLabel("CNPJ", { exact: true }), `${A}\n${B}\n${C}`);
  await expect(janela.getByTestId("nl-item-nome")).toHaveCount(3);
  await janela.getByTestId("cfg-nova-salvar").click();
  await page.waitForTimeout(4000);
  console.log("S2 posts", posts, "janela visível", await janela.isVisible(), "itens", await page.getByTestId("nl-item").count(), "corpo tem motivo", await page.getByText("Seu plano não permite mais lojas.").count());
  await expect.soft(janela).toBeVisible();
  await expect.soft(page.getByTestId("nl-item")).toHaveCount(1);
});

test("S3 NF-e: trocar de transportadora não deixa o endereço da outra", async ({ browser }) => {
  const { page, h } = await abrir(browser, "s3");
  await criar(page, h, "transportadoras", { tipo_pessoa: "PJ", nome: "Transportes Cadastrada", razao_social: "Transportes Cadastrada Ltda", documento: D });
  await page.goto("/fiscal/nfe/novo");
  await page.getByRole("radio", { name: /Remetente \(CIF\)/ }).click();
  await campo(page, "CNPJ da transportadora").fill(A);
  await expect(campo(page, "Endereço da transportadora")).toHaveValue(/Alfandega/i);
  await page.getByLabel("Buscar transportadora", { exact: true }).first().click();
  await page.locator('input[aria-label="Buscar transportadora"]').fill("Cadastrada");
  await page.getByRole("option", { name: /Transportes Cadastrada/ }).click();
  await page.waitForTimeout(1000);
  console.log("S3 nome", await campo(page, "Razão social da transportadora").inputValue(), "| doc", await campo(page, "CNPJ da transportadora").inputValue(), "| endereco", await campo(page, "Endereço da transportadora").inputValue(), "| cidade", await campo(page, "Cidade da transportadora").inputValue());
  await expect.soft(campo(page, "Endereço da transportadora")).toHaveValue("");
  // CNPJ trocado para um que a Receita não conhece: os dados do anterior ficam sob o novo número?
  await page.getByRole("button", { name: "Limpar transportadora" }).click();
  console.log("S3 depois de limpar: endereco", await campo(page, "Endereço da transportadora").inputValue(), "| cidade", await campo(page, "Cidade da transportadora").inputValue());
  await expect.soft(campo(page, "Endereço da transportadora")).toHaveValue("");
});

test("S4 NF-e: cliente escolhido e CNPJ trocado não mistura cadastros", async ({ browser }) => {
  const { page, h } = await abrir(browser, "s4");
  await criar(page, h, "clientes", { tipo_pessoa: "PJ", nome: "Cliente Sonda", razao_social: "Cliente Sonda Ltda", documento: D, ie: "123456789", im: "998877", tipo_contribuinte: 1, email: "c@nitrous.test", enderecos: [{ principal: true, cep: "44001000", logradouro: "Rua do Cadastro", numero: "7", complemento: "Sala 2", bairro: "Centro", cidade: "Feira de Santana", uf: "BA" }] });
  await page.goto("/fiscal/nfe/novo");
  await campo(page, "CPF ou CNPJ do destinatário").fill(D);
  await page.getByRole("button", { name: "Usar este cadastro", exact: true }).click();
  await page.locator(".fis-dest-resumo").getByRole("button", { name: /Editar/ }).click();
  const doc = campo(page, "CPF ou CNPJ do destinatário");
  const ler = async () => JSON.stringify({
    nome: await campo(page, "Razão social do destinatário").inputValue(), rua: await campo(page, "Logradouro").inputValue(), ie: await campo(page, "Inscrição estadual").inputValue().catch(() => "?"), im: await campo(page, "Inscrição municipal").inputValue(),
  });
  console.log("S4 cadastro", await ler());
  // o mesmo número, apagando e redigitando o último dígito: o cadastro escolhido não deveria mudar
  await doc.press("End");
  await doc.press("Backspace");
  await doc.press("5");
  await page.waitForTimeout(1500);
  const mesmo = await ler();
  console.log("S4 mesmo CNPJ redigitado", mesmo);
  expect.soft(JSON.parse(mesmo).rua).toBe("Rua do Cadastro");
  expect.soft(JSON.parse(mesmo).im).toBe("998877");
  // outro CNPJ: a IE do cliente anterior não pode ficar
  await doc.fill(B);
  await page.waitForTimeout(1500);
  const outro = await ler();
  console.log("S4 outro CNPJ", outro);
  expect.soft(JSON.parse(outro).ie).toBe("");
});

test("S5 Lojas: CEP digitado não se perde se salvar antes da resposta", async ({ browser }) => {
  const { page, h } = await abrir(browser, "s5");
  await page.goto("/configuracoes/lojas");
  await page.getByRole("button", { name: "Nova loja", exact: true }).click();
  const janela = page.getByRole("dialog", { name: "Nova loja" });
  await janela.getByTestId("nl-sem-cnpj").click();
  await janela.getByTestId("cfg-nova-nome").fill("Deposito Rapido");
  await janela.getByTestId("cfg-nova-cep").fill("44001000");
  await janela.getByTestId("cfg-nova-cep").press("Enter");
  await expect(janela).toBeHidden();
  await page.waitForTimeout(3500);
  const lojas = await (await page.request.get("/v1/lojas/gestao", { headers: h })).json();
  const l = lojas.find((x: any) => x.nome === "Deposito Rapido");
  console.log("S5 loja", JSON.stringify(l));
  expect.soft(l.cep).toBe("44001000");
});

test("S6 Lojas: nome e dados não sobram de um CNPJ trocado", async ({ browser }) => {
  const { page } = await abrir(browser, "s6");
  await page.goto("/configuracoes/lojas");
  await page.getByRole("button", { name: "Nova loja", exact: true }).click();
  const janela = page.getByRole("dialog", { name: "Nova loja" });
  const cnpj = janela.getByLabel("CNPJ", { exact: true });
  await cnpj.fill(A);
  await expect(janela.getByTestId("cfg-nova-nome")).toHaveValue("Loja Norte");
  await cnpj.fill(FORA);
  await expect(janela.getByTestId("cnpj-status")).toContainText("não encontrado");
  console.log("S6 nome com CNPJ não achado:", await janela.getByTestId("cfg-nova-nome").inputValue());
  await expect.soft(janela.getByTestId("cfg-nova-nome")).toHaveValue("");
  // um CNPJ já consultado no campo e depois uma lista colada: o primeiro some?
  await cnpj.fill(B);
  await expect(janela.getByTestId("cfg-nova-auto-0")).toBeVisible();
  await colar(cnpj, `${C}\n${D}`);
  await expect(janela.getByTestId("nl-item").first()).toBeVisible();
  console.log("S6 itens depois de colar com um já no campo:", await janela.getByTestId("nl-item").count());
  await expect.soft(janela.getByTestId("nl-item")).toHaveCount(3);
});
