import { expect, test } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico, SENHA } from "./helpers/empresa";
import { aplicarTema, semRolagemLateral, verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// CRM-G10: entrada de leads no computador, no tablet e no celular. O gestor liga o formulário público e gera o link; a pessoa
// preenche pela página pública (sem login); o lead cai na prospecção com a origem e o vendedor da região da carteira (CRM-G02).
// O formulário não revela a empresa por link errado (404 igual), a isca de robô não cria ficha e o contato repetido não duplica.
// Sem chave do Turnstile no E2E: o desafio fica desligado e a proteção é o limite, a isca e o link opaco.
test("leads: formulário público, vendedor da região, origem na prospecção e importação em todos os perfis", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const touch = perfil(info).toque;
  const email = emailUnico("crmg10", info);
  await cadastrarEmpresa(page, "Leads CRM-G10", email, { nome: "Admin CRMG10" });
  const api = await apiLogada(page.request, email);

  // ---- preparo (API): vendedora com acesso e a região «Salvador → Ana» ----
  const lojaId = (await api.get("/lojas"))[0].id as string;
  const grupo = await api.post("/grupos-acesso", { nome: "Vendedor leads", permissoes: ["prospeccao.ver", "prospeccao.editar", "rotas.visitar"] });
  const ana = (await api.post("/funcionarios", { nome: "Ana Leads", email: emailUnico("ana-leads", info), lojas: [lojaId], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } })).id as string;
  await api.post("/carteira/regioes", { nome: "Salvador", tipo: "cidade", uf: "BA", cidade: "Salvador", vendedor_id: ana });

  // ---- o gestor liga o formulário e gera o link, pela tela ----
  await page.goto("/cadastros/prospeccao");
  await page.getByTestId("leads-abrir").click();
  await expect(page.getByTestId("leads-config")).toBeVisible();
  await page.getByTestId("leads-loja").selectOption(lojaId);
  await page.getByRole("switch", { name: "Ativar o formulário público" }).click();
  await page.getByTestId("leads-titulo").fill("Peça sua tabela de preços");
  if (touch) await verificaLayout(page, { minimo: 44, navegacao: ".modal footer .btn, .modal select, .modal input" });
  await page.getByTestId("leads-gerar").click();
  const url = await page.getByTestId("leads-url").locator("input").inputValue();
  await page.getByTestId("leads-salvar").click();
  await expect(page.getByText("Entrada de leads salva.")).toBeVisible();
  const caminho = new URL(url).pathname;
  expect(caminho).toMatch(/^\/lead\/[A-Za-z0-9_-]{20,}$/);
  await semRolagemLateral(page);

  // ---- a pessoa abre o link e envia ----
  await page.goto(caminho);
  await expect(page.getByRole("heading", { level: 1, name: "Peça sua tabela de preços" })).toBeVisible();
  if (touch) await verificaLayout(page, { minimo: 44, navegacao: "form .btn, form input:not([type=checkbox]), form textarea", formularios: true });
  await semRolagemLateral(page);
  await page.getByTestId("lead-enviar").click(); // vazio: erros sob os campos, nada vai ao servidor
  await expect(page.getByText("Informe seu nome.")).toBeVisible();
  await expect(page.getByText("Aceite o contato para enviar.")).toBeVisible();
  await page.getByTestId("lead-nome").fill("Lead Salvador E2E");
  await page.getByTestId("lead-telefone").fill("(71) 99999-0011");
  await page.getByTestId("lead-email").fill("lead.salvador@nitrous.test");
  await page.getByTestId("lead-cidade").fill("Salvador");
  await page.getByTestId("lead-uf").fill("BA");
  await page.getByTestId("lead-mensagem").fill("Quero a tabela de preços.");
  await page.getByTestId("lead-consentimento").check();
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    await page.screenshot({ path: info.outputPath(`leads-formulario-${tema}.png`) });
  }
  await page.getByTestId("lead-enviar").click();
  await expect(page.getByTestId("lead-enviado")).toBeVisible();

  // ---- o mesmo contato de novo não duplica; a isca de robô não cria ficha; link errado dá o mesmo 404 ----
  const envia = async (nome: string, tel: string, isca = "") => {
    await page.goto(caminho);
    await page.getByTestId("lead-nome").fill(nome);
    await page.getByTestId("lead-telefone").fill(tel);
    await page.getByTestId("lead-consentimento").check();
    if (isca) await page.getByTestId("lead-isca").fill(isca, { force: true });
    await page.getByTestId("lead-enviar").click();
    await expect(page.getByTestId("lead-enviado")).toBeVisible(); // resposta igual para novo, repetido e robô
  };
  await envia("Lead Salvador E2E", "71 99999-0011");
  await envia("Robô E2E", "71 99999-0099", "http://spam.invalid");
  const leads = (await api.get("/campo/prospeccoes?origem=formulario")).items as { nome: string; vendedor: string; origem: string; email: string }[];
  expect(leads.map((l) => l.nome)).toEqual(["Lead Salvador E2E"]);
  expect(leads[0].vendedor).toBe("Ana Leads");
  expect(leads[0].email).toBe("lead.salvador@nitrous.test");
  await page.goto("/lead/" + "x".repeat(43));
  await expect(page.getByRole("heading", { name: "Este link não existe ou foi desativado." })).toBeVisible();

  // ---- a gestão vê o lead com a origem, filtra por ela e abre a ficha ----
  await page.goto("/cadastros/prospeccao");
  await page.getByRole("combobox", { name: "Origem" }).selectOption("formulario");
  const item = page.getByRole("link", { name: /Lead Salvador E2E/ });
  await expect(item).toBeVisible();
  await expect(item).toContainText("Formulário do site");
  await expect(item).toContainText("Ana Leads");
  await semRolagemLateral(page);
  await item.click();
  await expect(page.getByTestId("prospeccao-origem")).toContainText("Formulário do site");
  await expect(page.getByText("Quero a tabela de preços.")).toBeVisible();

  // ---- importação por planilha: o mesmo assistente dos cadastros ----
  await page.goto("/cadastros/prospeccao");
  await page.getByTestId("leads-importar").click();
  await expect(page).toHaveURL(/\/cadastros\/prospeccao\/importar$/);
  await expect(page.getByRole("heading", { level: 1, name: /Importar leads/ })).toBeVisible();
  await semRolagemLateral(page);
});
