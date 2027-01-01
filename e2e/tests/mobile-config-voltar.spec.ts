import { expect, test } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { perfil } from "./helpers/perfil";

// CEL-17: o «Voltar» de Configurações no celular sobe um nível por toque e sai de Configurações (nunca volta para a tela de onde
// acabou de sair), e «Logs do sistema» aparece no índice para quem tem a permissão.
test("Configurações no celular: voltar em sequência, endereço direto e logs do sistema", async ({ page, request }, info) => {
  test.skip(!perfil(info).celular, "o índice em grupos é só do celular");
  const { email } = await empresaPorApi(request, { prefixo: "cfg-voltar", empresa: "Voltar E2E", nome: "Operador Voltar", base }, info);
  await entrar(page, email, { exato: true, titulo: "Operador" });
  const titulo = (name: string) => expect(page.getByRole("heading", { level: 1, name })).toBeVisible();
  const voltar = () => page.getByRole("button", { name: "Voltar", exact: true }).click();
  const caminho = () => new URL(page.url()).pathname;

  // tocando: índice › grupo › seção, e o caminho inverso
  await page.goto("/configuracoes");
  await page.getByRole("link", { name: /Usuários e acessos/ }).click();
  await titulo("Usuários e acessos");
  await page.getByRole("link", { name: /Grupos de acesso/ }).click();
  await titulo("Grupos de acesso");
  await voltar();
  await titulo("Usuários e acessos");
  await voltar();
  await titulo("Configurações");
  await voltar();
  await expect.poll(caminho).toBe("/");

  // endereço aberto direto: grupo, índice, início
  await page.goto("/configuracoes/grupos");
  await titulo("Grupos de acesso");
  await voltar();
  await titulo("Usuários e acessos");
  await voltar();
  await titulo("Configurações");
  await voltar();
  await expect.poll(caminho).toBe("/");

  await page.goto("/configuracoes");
  await page.getByRole("link", { name: /Usuários e acessos/ }).click();
  await expect(page.getByRole("link", { name: /Logs do sistema/ })).toBeVisible();
});
