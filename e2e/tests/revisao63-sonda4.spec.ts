import { expect, test, type Page } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { respostaProblema } from "./helpers/falhar-rota";
import { TEMPO } from "./helpers/tempos";
import { cortinaSaiu, pedirNoTopo } from "./helpers/troca-loja";

// Sonda do revisor (descartável): o passo do CNPJ em «Configurar o Nitrous» com outra aba trocando de loja.

async function relerDepoisDaTroca(page: Page, lojaB: string) {
  let venceu = false;
  await page.route("**/v1/**", (rota) => {
    const r = rota.request();
    if (venceu || r.method() !== "GET" || r.url().includes("/v1/auth/") || r.url().includes("/v1/publico/")) return rota.fallback();
    venceu = true;
    return rota.fulfill(respostaProblema(401, "Unauthorized"));
  });
  const redeVolta = () => page.evaluate(() => {
    window.dispatchEvent(new Event("offline"));
    window.dispatchEvent(new Event("online"));
  });
  const dadosDeB = page.waitForResponse((r) => r.request().method() === "GET" && r.url().endsWith(`/v1/lojas/${lojaB}/empresa`) && r.ok(), { timeout: 60_000 });
  await expect(async () => {
    const eu = page.waitForResponse((r) => r.url().endsWith("/v1/auth/me") && r.ok(), { timeout: 3_000 });
    await page.clock.fastForward("06:00");
    await redeVolta();
    expect(((await (await eu).json()) as { loja_atual: { id: string } }).loja_atual.id).toBe(lojaB);
  }).toPass({ timeout: 40_000 });
  await dadosDeB;
}

test("sonda: passo do CNPJ sem nada digitado, outra aba troca, Continuar", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const a = "Matriz Sonda";
  const b = "Zona Sonda";
  const api = await empresaPorApi(request, { prefixo: "sonda4", empresa: a, nome: "Admin Sonda" }, info);
  await api.post("/lojas", { nome: b });
  const lojas = (await api.get("/lojas")) as { id: string; nome: string }[];
  const lojaA = lojas.find((l) => l.nome !== b)!;
  const lojaB = lojas.find((l) => l.nome === b)!;
  const gravar = async (id: string, cnpj: string, razao: string) => {
    const atual = (await api.get(`/lojas/${id}/empresa`)) as Record<string, unknown>;
    await api.put(`/lojas/${id}/empresa`, { ...atual, cnpj, razao_social: razao });
  };
  await gravar(lojaA.id, "11222333000181", "Razao da Matriz Sonda Ltda");
  await gravar(lojaB.id, "11444777000161", "Razao da Zona Sonda Ltda");
  await entrar(page, api.email, { aguardarSaida: true });

  await page.route("**/v1/consultas/cnpj/*", (r) => r.fulfill(respostaProblema(404, "Não encontrado")));
  await page.clock.install();
  await page.goto("/configurar?passo=cnpj");
  await expect(page.getByTestId("cfg-cnpj")).toHaveValue("11.222.333/0001-81");

  const outra = await page.context().newPage();
  await outra.goto("/orcamentos");
  await pedirNoTopo(outra, b);
  await cortinaSaiu(outra);
  await expect(outra.getByTestId("loja-atual").locator(".n")).toContainText(b);
  await outra.close();

  page.on("request", (r) => {
    const u = new URL(r.url());
    if (u.pathname.startsWith("/v1/")) console.log("SONDA pedido", r.method(), u.pathname);
  });
  page.on("response", (r) => {
    const u = new URL(r.url());
    if (u.pathname.startsWith("/v1/")) console.log("SONDA resposta", r.status(), u.pathname);
  });
  await relerDepoisDaTroca(page, lojaB.id);
  console.log("SONDA campo depois de reler:", await page.getByTestId("cfg-cnpj").inputValue());

  const escritas: string[] = [];
  page.on("response", (r) => {
    const q = r.request();
    if (q.method() === "PUT") escritas.push(`${new URL(r.url()).pathname} ${r.status()} x-loja=${q.headers()["x-nitrous-loja"]}`);
  });
  const gravada = page.waitForResponse((r) => r.request().method() === "PUT" && /\/v1\/lojas\/[^/]+\/empresa$/.test(r.url()), { timeout: 30_000 });
  await page.getByTestId("cfg-continuar").click();
  await gravada.catch(() => console.log("SONDA nenhuma gravação")); // melhor-esforço: sem gravação também é um resultado da sonda
  console.log("SONDA lojaA", lojaA.id, "lojaB", lojaB.id);
  console.log("SONDA escritas", JSON.stringify(escritas));
  const depois = (await api.get(`/lojas/${lojaB.id}/empresa`)) as { cnpj: string; razao_social: string };
  console.log("SONDA loja B depois:", depois.cnpj, depois.razao_social);
  // o certo: a loja B continua com os dados dela
  expect(depois.razao_social).toBe("Razao da Zona Sonda Ltda");
});
