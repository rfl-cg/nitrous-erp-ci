import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { capturar } from "./helpers/capturas";
import { respostaProblema } from "./helpers/falhar-rota";
import { conferirLayout, criarDono, descartarPreenchido, entrarNoConsole, irPara } from "./helpers/console";
import { entrar } from "./helpers/empresa";
import { semRolagemLateral, aplicarTema } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";

// CD-46: termos de uso. O banco é comum a todos os specs, então nenhuma versão é publicada de verdade: o aceite real é coberto pelos
// testes Go, e aqui o estado «há versão pendente» vem de uma resposta simulada.
const VERSAO = "0198a000-0000-7000-8000-000000000001";
const TEXTO = "Texto inventado para o teste.\n" + "Cláusula de exemplo com uma sequência longa: " + "x".repeat(160) + "\n" + "Linha de exemplo.\n".repeat(60);

test("sem versão publicada, o ERP não apresenta termos; com versão pendente, a pessoa lê e aceita", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email } = await empresaPorApi(request, { prefixo: "termos", empresa: "Termos E2E", nome: "Dono Termos", base }, info);

  // o servidor de verdade não devolve pendência e nada aparece
  const resposta = page.waitForResponse((r) => r.url().includes("/v1/termos/pendente"));
  await entrar(page, email, { exato: true, titulo: "Dono" });
  expect(await (await resposta).json()).not.toHaveProperty("pendente");
  await expect(page.getByTestId("aviso-termos")).toHaveCount(0);

  let aceito = false;
  await page.route("**/v1/termos/pendente", (rota) => rota.fulfill({
    json: aceito ? {} : { pendente: { id: VERSAO, versao: 2, titulo: "Termos de uso de exemplo", texto: TEXTO, publicado_em: "2026-01-15T12:00:00Z" } },
  }));
  await page.route(`**/v1/termos/${VERSAO}/aceitar`, (rota) => { aceito = true; return rota.fulfill({ status: 204 }); });
  await page.reload();
  const aviso = page.getByTestId("aviso-termos");
  await expect(aviso).toContainText("Termos de uso pendentes de aceite.");

  // o aviso não trava: a leitura pode ficar para depois
  await aviso.getByRole("button", { name: "Ler os termos" }).click();
  const janela = page.getByRole("dialog", { name: "Termos de uso" });
  await expect(janela).toContainText("Versão 2");
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    await semRolagemLateral(page, { mensagem: `termos (${tema})` });
  }
  await aplicarTema(page, "light");
  await capturar(page, info, "cd46", "termos");
  await janela.getByRole("button", { name: "Ler depois" }).click();
  await expect(janela).toBeHidden();
  await expect(aviso).toBeVisible();

  await aviso.getByRole("button", { name: "Ler os termos" }).click();
  await janela.getByRole("button", { name: "Aceitar os termos" }).click();
  await expect(janela).toBeHidden();
  await expect(aviso).toHaveCount(0);
});

test("versão publicada com a janela aberta: o aceite espera a abertura do texto atual", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email } = await empresaPorApi(request, { prefixo: "termos2", empresa: "Termos Troca E2E", nome: "Dono Troca", base }, info);
  let versao = { id: VERSAO, versao: 2, titulo: "Termos de uso de exemplo", texto: "Texto anterior.", publicado_em: "2026-01-15T12:00:00Z" };
  await page.route("**/v1/termos/pendente", (rota) => rota.fulfill({ json: { pendente: versao } }));
  await page.route(`**/v1/termos/${VERSAO}/aceitar`, (rota) => {
    versao = { ...versao, id: "0198a000-0000-7000-8000-000000000002", versao: 3, texto: "Texto atual." };
    return rota.fulfill(respostaProblema(409, "Conflict", { detail: "Os termos foram atualizados." }));
  });
  await entrar(page, email, { exato: true, titulo: "Dono" });
  await page.getByTestId("aviso-termos").getByRole("button", { name: "Ler os termos" }).click();
  const janela = page.getByRole("dialog", { name: "Termos de uso" });
  await janela.getByRole("button", { name: "Aceitar os termos" }).click();
  await expect(janela.getByRole("button", { name: "Aceitar os termos" })).toBeDisabled();
  await janela.getByRole("button", { name: "Abrir o texto atual" }).click();
  await expect(janela).toContainText("Texto atual.");
  await expect(janela.getByRole("button", { name: "Aceitar os termos" })).toBeEnabled();
});

test("app do vendedor: o aviso dos termos aparece, mas nunca sobre um pedido em andamento", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email } = await empresaPorApi(request, { prefixo: "termos3", empresa: "Termos Campo E2E", nome: "Dono Campo", base }, info);
  await page.route("**/v1/termos/pendente", (rota) => rota.fulfill({ json: { pendente: { id: VERSAO, versao: 2, titulo: "Termos de uso de exemplo", texto: "Texto.", publicado_em: "2026-01-15T12:00:00Z" } } }));
  await entrar(page, email, { exato: true, titulo: "Dono" });
  await page.goto("/campo");
  await expect(page.getByTestId("aviso-termos")).toBeVisible();
  await semRolagemLateral(page, { mensagem: "termos no app do vendedor" });
  await capturar(page, info, "cd46", "termos-campo");
  await page.goto("/campo/pedido");
  await expect(page.getByTestId("campo")).toBeVisible();
  await expect(page.getByTestId("aviso-termos")).toHaveCount(0);
});

test("console: a publicação de termos explica o efeito e pergunta antes de descartar o texto", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);
  await irPara(page, /^Termos e privacidade$/);
  await expect(page.getByRole("heading", { level: 1, name: "Termos e privacidade" })).toBeVisible();
  await expect(page.getByText("Nenhuma versão publicada")).toBeVisible();
  await conferirLayout(page, info, "termos e privacidade");

  await page.getByRole("button", { name: "Publicar versão" }).click();
  const janela = page.getByRole("dialog", { name: "Publicar versão dos termos" });
  await expect(janela).toContainText("O uso do sistema não é bloqueado.");
  await janela.getByLabel("Título").fill("Rascunho de exemplo");
  await janela.getByLabel("Texto dos termos").fill(TEXTO);
  await janela.getByRole("button", { name: "Cancelar" }).click();
  await descartarPreenchido(janela);
  await expect(janela).toBeHidden();
});
