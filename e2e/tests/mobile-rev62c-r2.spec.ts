import { expect, test, type Page } from "@playwright/test";
import { cadastrarEmpresa, clienteApi, emailUnico, SENHA } from "./helpers/empresa";
import { aplicarTema, semRolagemLateral } from "./helpers/layout";
import { respostaProblema } from "./helpers/falhar-rota";
import { contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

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

test("R8 onboarding e CNPJ em 360: medidas e imagens", async ({ browser }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const { page } = await abrir(browser, "r8");
  const largura = page.viewportSize()!.width;
  const foto = async (nome: string) => {
    for (const tema of ["light", "dark"] as const) {
      await aplicarTema(page, tema);
      await info.attach(`${info.project.name}-${largura}-${tema}-${nome}`, { body: await page.screenshot(), contentType: "image/png" });
    }
  };
  await page.goto("/cadastros/clientes/novo?completo=1");
  const doc = page.getByTestId("documento");
  await doc.fill(A);
  await expect(campo(page, "Razão social")).toHaveValue("FILIAL NORTE DE TESTE LTDA");
  await page.addStyleTag({ content: '@media (max-width: 380px) { .inbtn:has([data-testid="documento"]) { flex-wrap: wrap; gap: 8px } .inbtn:has([data-testid="documento"]) input { flex: 1 1 100%; border-radius: var(--radius) } .inbtn:has([data-testid="documento"]) .btn { flex: 1; margin-left: 0; border-radius: var(--radius); justify-content: center } }' });
  const m = await doc.evaluate((el: HTMLInputElement) => ({ visivel: el.clientWidth, texto: el.scrollWidth }));
  console.log("R8 campo CNPJ com o CSS proposto", largura, JSON.stringify(m));
  await doc.scrollIntoViewIfNeeded();
  await foto("css");
  await page.goto("/configurar?passo=lojas");
  await page.getByTestId("cfg-add-loja").click({ timeout: 30_000 });
  const nova = page.getByTestId("cfg-nova");
  await nova.getByRole("textbox").first().fill(B);
  await expect(page.getByTestId("cfg-nova-nome")).toHaveValue("Loja Sul");
  const b = await page.getByTestId("cfg-nova-salvar").boundingBox();
  const c = await page.getByTestId("cfg-continuar").boundingBox();
  console.log("R8 onboarding", largura, "altura", page.viewportSize()!.height, "adicionar", JSON.stringify(b), "continuar", JSON.stringify(c));
  await foto("onboarding");
  // reprova de propósito: o relatório (com as imagens) só sobe quando falha
  expect.soft("imagens").toBe("enviadas");
});
