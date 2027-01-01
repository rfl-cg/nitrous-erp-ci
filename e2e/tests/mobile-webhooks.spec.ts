import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { expect, test } from "@playwright/test";
import { semRolagemLateral } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { API_BASE as base } from "./helpers/ambiente";

// W-03: Configurações › Webhooks de saída: cadastro com os eventos do catálogo, segredo mostrado uma vez, enviar teste,
// histórico de entregas (falha e nova tentativa), reenviar, girar o segredo, pausar, editar e excluir.
// Roda no computador e nos perfis de toque (o nome mobile-*.spec.ts liga os três). O destino é uma porta fechada do próprio
// contêiner da API: o ambiente dev aceita http local, e a conexão recusada exercita o caminho de falha.

test("webhooks: cadastro, segredo, teste, histórico, reenvio, giro, pausa e exclusão", async ({ page, request }, info) => {
  const { email, post } = await empresaPorApi(request, { prefixo: "webhooks", empresa: "Webhooks E2E", nome: "Operador Webhooks", base }, info);

  await entrar(page, email, { exato: true, titulo: "Operador" });

  // lista vazia
  await page.goto("/configuracoes/webhooks");
  await expect(page.getByRole("heading", { level: 1, name: "Webhooks de saída" })).toBeVisible();
  await expect(page.getByText("Nenhum webhook ainda")).toBeVisible();
  await semRolagemLateral(page);

  // cadastro: endereço de metadados de nuvem é recusado
  await page.getByTestId("webhook-novo").click();
  await expect(page.getByTestId("webhook-form")).toBeVisible();
  await page.getByTestId("webhook-nome").fill("ERP E2E");
  await page.getByTestId("webhook-url").fill("http://169.254.169.254/latest/meta-data");
  await page.getByTestId("grupo-cliente").check();
  await page.getByTestId("webhook-salvar").click();
  await expect(page.getByTestId("webhook-form").getByText(/interno e não é permitido/)).toBeVisible();
  await semRolagemLateral(page);
  // sem evento: a tela pede
  await page.getByTestId("grupo-cliente").uncheck();
  await page.getByTestId("webhook-url").fill("http://127.0.0.1:9/hook");
  await page.getByTestId("webhook-salvar").click();
  await expect(page.getByText("Selecione pelo menos um evento.")).toBeVisible();
  // um tipo solto, depois o grupo inteiro
  await page.getByTestId("evento-cliente.criado").check();
  await expect(page.getByTestId("grupo-cliente")).not.toBeChecked();
  await page.getByTestId("grupo-cliente").check();
  await expect(page.getByTestId("evento-cliente.excluido")).toBeChecked();
  await page.getByTestId("evento-cliente.excluido").uncheck();
  await expect(page.getByTestId("grupo-cliente")).not.toBeChecked();
  await expect(page.getByTestId("evento-cliente.criado")).toBeChecked();
  await page.getByTestId("grupo-cliente").check();
  await page.getByTestId("webhook-salvar").click();

  // o segredo aparece uma vez
  const seg = (await page.getByTestId("webhook-segredo").textContent()) ?? "";
  expect(seg).toMatch(/^whsec_[0-9a-f]{48}$/);
  await semRolagemLateral(page);
  await page.getByTestId("segredo-copiei").click();
  await expect(page.getByRole("heading", { level: 1, name: "ERP E2E" })).toBeVisible();
  await expect(page.getByText(seg)).toHaveCount(0);

  // enviar teste: a conexão é recusada; a falha aparece no histórico e no detalhe
  await page.getByTestId("detalhe-testar").click();
  if (perfil(info).celular) await page.getByRole("dialog", { name: "Enviar um teste?" }).getByRole("button", { name: "Enviar teste" }).click();
  await expect(page.getByText(/O teste falhou/)).toBeVisible();
  const verTeste = page.getByRole("button", { name: "Ver entrega de webhook.teste" });
  await expect(verTeste).toBeVisible();
  await semRolagemLateral(page);
  await verTeste.click();
  const detalhe = page.getByTestId("entrega-detalhe");
  await expect(detalhe).toContainText("http://127.0.0.1:9/hook");
  await expect(detalhe).toContainText("webhook.teste");
  await expect(detalhe.getByText("Corpo enviado")).toBeVisible();
  await expect(page.getByTestId("entrega-reenviar")).toHaveCount(0); // o teste não é reenviado
  await semRolagemLateral(page);
  await page.getByRole("button", { name: "Fechar", exact: true }).last().click();
  await expect(detalhe).toHaveCount(0);

  // um evento de verdade (cliente criado) falha e fica esperando nova tentativa
  await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Webhook E2E" });
  await expect(page.getByText(/Nova tentativa/).first()).toBeVisible({ timeout: 30_000 });
  await page.getByTestId("filtro-falhas").check();
  await expect(page.getByRole("button", { name: "Ver entrega de cliente.criado" })).toBeVisible();
  await page.getByRole("button", { name: "Ver entrega de cliente.criado" }).click();
  await expect(page.getByTestId("entrega-detalhe")).toContainText(/Em nova tentativa/);
  await page.getByTestId("entrega-reenviar").click();
  if (perfil(info).celular) await page.getByRole("dialog", { name: "Reenviar a entrega?" }).getByRole("button", { name: "Reenviar entrega" }).click();
  await expect(page.getByText("Entrega na fila para reenvio.")).toBeVisible();
  await page.getByTestId("filtro-falhas").uncheck();

  // segredo: só o final; girar mostra outro e mantém o antigo por 24 h
  await page.getByRole("tab", { name: "Segredo" }).click();
  await expect(page.getByTestId("webhook-segredo-aba")).toContainText(`whsec_…${seg.slice(-4)}`);
  await page.getByTestId("segredo-girar").click();
  await page.getByRole("button", { name: "Gerar novo segredo", exact: true }).last().click();
  const novo = (await page.getByTestId("webhook-segredo").textContent()) ?? "";
  expect(novo).toMatch(/^whsec_[0-9a-f]{48}$/);
  expect(novo).not.toBe(seg);
  await page.getByTestId("segredo-copiei").click();
  await expect(page.getByTestId("webhook-segredo-aba")).toContainText("Segredo anterior");
  await semRolagemLateral(page);

  // editar e pausar
  await page.getByTestId("detalhe-editar").click();
  await page.getByTestId("webhook-nome").fill("ERP E2E renomeado");
  await page.getByTestId("webhook-salvar").click();
  await expect(page.getByText("Webhook salvo.")).toBeVisible();
  await expect(page.getByRole("heading", { level: 1, name: "ERP E2E renomeado" })).toBeVisible();
  await page.getByTestId("detalhe-ativo").click();
  await expect(page.getByText("Webhook pausado.")).toBeVisible();
  await expect(page.getByTestId("detalhe-ativo")).toHaveText("Reativar");
  await page.getByTestId("detalhe-ativo").click();
  await expect(page.getByTestId("detalhe-ativo")).toHaveText("Pausar");

  // a pausa cancelou a entrega que esperava nova tentativa: religado, um botão a devolve à fila
  await expect(page.getByTestId("webhook-canceladas")).toContainText("cancelada");
  await semRolagemLateral(page);
  await page.getByTestId("reenviar-canceladas").click();
  await page.getByRole("button", { name: "Reenviar", exact: true }).last().click();
  await expect(page.getByText("1 entrega na fila para reenvio.")).toBeVisible();
  await expect(page.getByTestId("webhook-canceladas")).toHaveCount(0);

  // lista: o teste fica visível sem passar o mouse
  await page.goto("/configuracoes/webhooks");
  await expect(page.getByText("ERP E2E renomeado").first()).toBeVisible();
  await expect(page.getByRole("button", { name: "Enviar teste para ERP E2E renomeado" })).toBeVisible();
  await semRolagemLateral(page);
  await page.getByRole("link", { name: "Abrir ERP E2E renomeado" }).click();
  await expect(page.getByTestId("webhook-detalhe")).toBeVisible();

  // excluir
  await page.getByRole("tab", { name: "Configuração" }).click();
  await page.getByTestId("detalhe-excluir").click();
  await page.getByRole("button", { name: "Excluir", exact: true }).last().click();
  await expect(page.getByText("Nenhum webhook ainda")).toBeVisible();
});
