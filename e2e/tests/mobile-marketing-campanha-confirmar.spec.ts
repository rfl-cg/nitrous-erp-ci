import { conferirAlturaDeToque } from "./helpers/layout";
import { expect, test, type APIRequestContext, type Page } from "@playwright/test";
import { cadastrarConfirmado } from "./helpers/confirmacao-email";
import { SENHA } from "./helpers/empresa";
import { ehCelular } from "./helpers/navegacao";
import { TEMPO } from "./helpers/tempos";

// UI-11: «Cancelar envio» e «Excluir rascunho» pedem confirmação no modal do produto (não no confirm() do navegador).
const segredo = process.env.E2E_MARKETING_WEBHOOK;

type Auth = { headers: { Authorization: string } };

async function preparar(page: Page, sufixo: string): Promise<Auth> {
  const conta = await cadastrarConfirmado(page.request, "/v1/auth/cadastro?modo=cookie", { data: {
    empresa: "Confirmar Campanha E2E", nome: "Admin", email: `mk-confirmar-${sufixo}@nitrous.test`, senha: SENHA,
  } });
  expect(conta.ok(), await conta.text()).toBeTruthy();
  const headers = { Authorization: `Bearer ${(await conta.json()).access_token}` };
  const acesso = await page.request.post("/v1/primeiro-acesso/encerrar", { headers, data: { acao: "dispensar" } });
  expect(acesso.ok(), await acesso.text()).toBeTruthy();
  return { headers };
}

async function criarRascunho(request: APIRequestContext, { headers }: Auth, nome: string) {
  const r = await request.post("/v1/marketing/campanhas", { headers, data: {
    nome, assunto: "Ofertas da semana", combinar: "e", condicoes: [], blocos: [{ tipo: "titulo", texto: "Olá" }],
  } });
  expect(r.ok(), await r.text()).toBeTruthy();
  return (await r.json()) as { id: string; versao: number };
}

async function situacaoDe(request: APIRequestContext, { headers }: Auth, id: string) {
  const r = await request.get(`/v1/marketing/campanhas/${id}`, { headers });
  return r.status() === 404 ? "excluida" : ((await r.json()).situacao as string);
}

// CEL-16B: no celular a ação da promoção fica no detalhe, que a linha abre; o computador e o tablet a têm na própria linha.
async function acionar(page: Page, nome: string, acao: string) {
  if (await ehCelular(page)) {
    const folha = page.getByTestId("mk-detalhe-promocao");
    if (!(await folha.count())) await page.getByTestId("linha-promocao").filter({ hasText: nome }).getByRole("button").click();
    await folha.getByRole("button", { name: acao, exact: true }).click();
    return;
  }
  await page.getByRole("listitem").filter({ hasText: nome }).getByRole("button", { name: acao, exact: true }).click();
}

// O confirm() do navegador nunca pode abrir: se abrir, o teste falha.
function proibirDialogoNativo(page: Page) {
  const abertos: string[] = [];
  page.on("dialog", async (d) => { abertos.push(d.message()); await d.dismiss(); });
  return abertos;
}

test("«Excluir rascunho» abre o modal; «Cancelar» não exclui e o botão de perigo exclui", async ({ browser, baseURL, viewport, isMobile, hasTouch, deviceScaleFactor }, info) => {
  test.setTimeout(TEMPO.outro(90_000));
  const page = await browser.newPage({ baseURL, viewport, isMobile, hasTouch, deviceScaleFactor, reducedMotion: "reduce" });
  const nativos = proibirDialogoNativo(page);
  try {
    const auth = await preparar(page, `${Date.now()}-${info.project.name}-ex`);
    const { id } = await criarRascunho(page.request, auth, "Rascunho para excluir");
    await page.goto("/marketing/promocoes");
    const linha = page.locator("li").filter({ hasText: "Rascunho para excluir" });
    await acionar(page, "Rascunho para excluir", "Excluir");

    const modal = page.getByRole("dialog", { name: "Excluir o rascunho?" });
    await expect(modal).toBeVisible();
    const alvos = await modal.getByRole("button").evaluateAll((bs) => bs.filter((b) => (b as HTMLElement).checkVisibility()).map((b) => b.getBoundingClientRect().height));
    if (isMobile) for (const h of alvos) conferirAlturaDeToque(h);

    await modal.getByRole("button", { name: "Cancelar", exact: true }).click();
    await expect(modal).toBeHidden();
    await expect(linha).toBeVisible();
    expect(await situacaoDe(page.request, auth, id)).toBe("rascunho");

    await acionar(page, "Rascunho para excluir", "Excluir");
    await page.getByRole("dialog", { name: "Excluir o rascunho?" }).getByRole("button", { name: "Excluir", exact: true }).click();
    await expect(linha).toHaveCount(0);
    expect(await situacaoDe(page.request, auth, id)).toBe("excluida");
    expect(nativos).toEqual([]);
  } finally {
    await page.close();
  }
});

test("«Cancelar envio» abre o modal; «Cancelar» mantém a promoção e o botão de perigo cancela", async ({ browser, baseURL, viewport, isMobile, hasTouch, deviceScaleFactor }, info) => {
  test.skip(!segredo, "A pilha precisa do envio de promoções ativo (Mailpit de marketing e segredo do webhook de teste).");
  test.setTimeout(TEMPO.outro(90_000));
  const page = await browser.newPage({ baseURL, viewport, isMobile, hasTouch, deviceScaleFactor, reducedMotion: "reduce" });
  const nativos = proibirDialogoNativo(page);
  try {
    const auth = await preparar(page, `${Date.now()}-${info.project.name}-ca`);
    const rascunho = await criarRascunho(page.request, auth, "Promoção para cancelar");
    const futuro = new Date(Date.now() + 30 * 24 * 3600 * 1000).toISOString();
    const agendada = await page.request.post(`/v1/marketing/campanhas/${rascunho.id}/enviar`, { headers: auth.headers, data: { agendada_para: futuro, versao: rascunho.versao } });
    expect(agendada.ok(), await agendada.text()).toBeTruthy();

    await page.goto("/marketing/promocoes");
    const linha = page.locator("li").filter({ hasText: "Promoção para cancelar" });
    await acionar(page, "Promoção para cancelar", "Cancelar envio");

    const modal = page.getByRole("dialog", { name: "Cancelar o envio?" });
    await expect(modal).toBeVisible();
    const alvos = await modal.getByRole("button").evaluateAll((bs) => bs.filter((b) => (b as HTMLElement).checkVisibility()).map((b) => b.getBoundingClientRect().height));
    if (isMobile) for (const h of alvos) conferirAlturaDeToque(h);

    // CEL-16B: no celular o botão que desiste diz o que acontece; «Cancelar» ao lado de «Cancelar envio» era ambíguo
    await modal.getByRole("button", { name: (await ehCelular(page)) ? "Manter envio" : "Cancelar", exact: true }).click();
    await expect(modal).toBeHidden();
    expect(await situacaoDe(page.request, auth, rascunho.id)).toBe("agendada");

    await acionar(page, "Promoção para cancelar", "Cancelar envio");
    await page.getByRole("dialog", { name: "Cancelar o envio?" }).getByRole("button", { name: "Cancelar envio", exact: true }).click();
    await expect.poll(() => situacaoDe(page.request, auth, rascunho.id)).toBe("cancelada");
    await expect(linha.getByText("Cancelada", { exact: true })).toBeVisible();
    expect(nativos).toEqual([]);
  } finally {
    await page.close();
  }
});
