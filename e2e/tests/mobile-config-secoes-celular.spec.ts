import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { expect, test } from "@playwright/test";
import { semRolagemLateral } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// CEL-17B: no celular, as seções de mensagens, integrações, agentes e migração abrem com o topo do CEL-17A (com «Voltar»),
// os botões da tela logo abaixo e sem rolagem lateral. No computador e no tablet continuam como antes. Nada é enviado.

const SECOES: [rota: string, titulo: string, acao?: string][] = [
  ["emails", "E-mails", "Salvar"],
  ["canais-mensagem", "Canais de mensagem"],
  ["avisos-email", "Avisos por e-mail", "Salvar avisos"],
  ["resumo-diario", "Resumo diário", "Salvar"],
  ["cobranca", "Cobrança", "Salvar cobrança"],
  ["satisfacao", "Satisfação pós-venda", "Salvar"],
  ["integracoes", "Integrações", "Sugerir integração"],
  ["aplicativos", "Aplicativos conectados"],
  ["chaves-api", "Chaves de API (MCP)", "Nova chave"],
  ["aprovacoes-mcp", "Aprovações"],
  ["webhooks", "Webhooks de saída", "Novo webhook"],
  ["contabilidade", "Contabilidade"],
  ["vendas-campo", "Estoque no catálogo do vendedor", "Salvar"],
  ["migracao-gestaoclick", "Migrar do GestãoClick"],
];

test("configurações no celular: cada seção com topo, ação e sem rolagem lateral", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const { email } = await empresaPorApi(request, { prefixo: "secoes17b", empresa: "Seções E2E", nome: "Operador Seções", base }, info);
  await entrar(page, email, { exato: true, titulo: "Operador" });
  const celular = perfil(info).celular;

  for (const [rota, titulo, acao] of SECOES) {
    await page.goto(`/configuracoes/${rota}`);
    // «Aprovações» ou «Aprovações de agentes», conforme a permissão
    await expect(page.getByRole("heading", { level: 1, name: titulo, exact: rota !== "aprovacoes-mcp" })).toBeVisible();
    await expect(page.locator(".spinner")).toHaveCount(0);
    await semRolagemLateral(page);
    await expect(page.locator(".cfg-cel-topo")).toHaveCount(celular ? 1 : 0);
    if (!celular) continue;
    await expect(page.getByRole("button", { name: "Voltar", exact: true })).toBeVisible();
    if (acao) await expect(page.getByRole("button", { name: acao, exact: true }).first()).toBeVisible();
  }
});

test("configurações no celular: alteração não salva pergunta antes de sair", async ({ page, request }, info) => {
  test.skip(!perfil(info).celular, "a pergunta é só do celular");
  const { email } = await empresaPorApi(request, { prefixo: "secoes17b-sair", empresa: "Seções Sair E2E", nome: "Operador Sair", base }, info);
  await entrar(page, email, { exato: true, titulo: "Operador" });

  await page.goto("/configuracoes/avisos-email");
  const aviso = page.getByRole("switch", { name: "Ativar o aviso de contas a pagar vencendo" });
  const antes = await aviso.getAttribute("aria-checked");
  await aviso.click();
  await expect(aviso).not.toHaveAttribute("aria-checked", antes ?? "");
  await page.getByRole("button", { name: "Voltar", exact: true }).click();
  await page.getByRole("button", { name: "Continuar editando" }).click();
  await expect(aviso).not.toHaveAttribute("aria-checked", antes ?? "");
});
