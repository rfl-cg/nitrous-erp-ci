import { expect, test } from "@playwright/test";
import { CNPJ_LOJA, configFiscal } from "./helpers/nfse";
import { xmlNota } from "./helpers/nfe-xml";
import { DIA_FISCAL, MEIO_DIA_FISCAL } from "./datas";
import { semRolagemLateral } from "./helpers/layout";
import { cadastrarEmpresa, emailUnico, SENHA, entrar } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// R-11: relatórios de NF-e e NFC-e na tela única. Roda nos projetos de computador, celular e tablet.
// Nada toca a SEFAZ: a nota entra por XML fictício (importação) e fica autorizada.

test("R-11 NF-e e NFC-e na tela única, sem rolagem lateral", async ({ browser }, testInfo) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const page = await browser.newPage();
  const run = `${Date.now()}-${testInfo.project.name}`;
  const email = emailUnico("fiscal-rel", testInfo);
  try {
    await cadastrarEmpresa(page, `Fiscal Rel ${run}`, email, { nome: "Admin Fiscal" });
    const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
    expect(login.ok()).toBeTruthy();
    const headers = { Authorization: `Bearer ${(await login.json()).access_token}` };
    const cfg = await page.request.put("/v1/fiscal/config", { headers, data: configFiscal("Mercado Fiscal Ltda", "Mercado Fiscal") });
    expect(cfg.ok(), await cfg.text()).toBeTruthy();
    const imp = await page.request.post("/v1/fiscal/nfe/importar-xml", { headers, multipart: { arquivos: { name: "nota.xml", mimeType: "text/xml", buffer: Buffer.from(xmlNota(CNPJ_LOJA, "Mercado Fiscal Ltda", "99999999000191", "Cliente Fiscal Relatorio Ltda", 701, { vICMS: "3.60" })) } } });
    expect(imp.ok(), await imp.text()).toBeTruthy();

    await page.clock.setFixedTime(MEIO_DIA_FISCAL); // o relatório abre no mês do navegador, o mesmo do XML

    // Hub: o grupo Fiscal lista NF-e e NFC-e.
    await page.goto("/relatorios/fiscal");
    await expect(page.getByTestId("relatorio-nfe")).toBeVisible();
    await expect(page.getByTestId("relatorio-nfce")).toBeVisible();

    await page.goto("/relatorios/fiscal/nfe");
    await expect(page.getByRole("heading", { level: 1 })).toHaveText("NF-e");
    await expect(page.getByText("Erro ao carregar")).toHaveCount(0);
    await expect(page.getByTestId("rel-tabela")).toContainText("Cliente Fiscal Relatorio Ltda");
    await expect(page.getByTestId("rel-tabela")).toContainText("Aprovada");
    const impostos = page.getByTestId("rel-impostos");
    await expect(impostos).toContainText("ICMS");
    await expect(impostos).toContainText("3,60");
    await expect(impostos).toContainText("IPI");
    await semRolagemLateral(page, { referencia: "janela" });

    const csv = await page.request.get(`/v1/relatorios/nfe/exportar?formato=csv&de=${DIA_FISCAL}&ate=${DIA_FISCAL}`, { headers });
    expect(csv.ok()).toBeTruthy();
    expect(await csv.text()).toContain("Cliente Fiscal Relatorio Ltda");

    await page.goto("/relatorios/fiscal/nfce");
    await expect(page.getByRole("heading", { level: 1 })).toHaveText("NFC-e");
    await expect(page.getByText("Erro ao carregar")).toHaveCount(0);
    await expect(page.getByTestId("rel-impostos")).not.toContainText("IPI");
    await expect(page.getByTestId("rel-impostos")).toContainText("COFINS");
    await semRolagemLateral(page, { referencia: "janela" });

    // Sem a permissão fiscal, o usuário não vê os relatórios.
    const me = await (await page.request.get("/v1/auth/me", { headers })).json();
    const grupo = await (await page.request.post("/v1/grupos-acesso", { headers, data: { nome: "Só cadastros", permissoes: ["relatorios.cadastros.ver", "cadastros.clientes.ver"] } })).json();
    const comumEmail = `comum-${email}`;
    const f = await page.request.post("/v1/funcionarios", { headers, data: { nome: "Consulta", email: comumEmail, lojas: [me.loja_atual.id], horario: { entrada: "00:00", inicio_almoco: "12:00", fim_almoco: "12:00", saida: "23:59", dias: [0, 1, 2, 3, 4, 5, 6] }, acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } } });
    expect(f.ok(), await f.text()).toBeTruthy();
    const comum = await browser.newPage();
    try {
      await entrar(comum, comumEmail, { exato: true, aguardarSaida: true });
      await comum.goto("/relatorios");
      await expect(comum.getByTestId("relatorio-clientes")).toBeVisible();
      await expect(comum.getByTestId("relatorio-nfe")).toHaveCount(0);
      await expect(comum.getByTestId("relatorio-nfce")).toHaveCount(0);
    } finally {
      await comum.close();
    }
  } finally {
    await page.close();
  }
});
