import { randomUUID } from "node:crypto";
import { expect, test } from "@playwright/test";
import { verificaLayout, emTodasAsLarguras } from "./helpers/layout";
import { cadastrarEmpresa, SENHA, entrar } from "./helpers/empresa";
import { contextoDoPerfil, perfil } from "./helpers/perfil";
import { API_BASE as api } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";
import { abrirMaisDoCampo } from "./helpers/navegacao";

const latitude = -12.9714;
const longitude = -38.5014;
const png = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==", "base64");

test("cadastra uma fachada sem sinal, revisa a duplicidade e abre a prospecção pela rota", async ({ browser }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const u = info.project.use;
  const contexto = await contextoDoPerfil(browser, info, {
    viewportPadrao: { width: 1920, height: 1080 }, geolocation: { latitude, longitude, accuracy: 9 }, permissions: ["geolocation"],
  });
  const page = await contexto.newPage();
  const sufixo = randomUUID().slice(0, 8);
  const email = `prospec.${sufixo}@nitrous.test`;
  const base = "/v1/campo/prospeccoes";
  try {
    await contexto.route("**/tile.openstreetmap.org/**", (route) => route.fulfill({ contentType: "image/png", body: png }));
    await cadastrarEmpresa(page, `Prospecção ${sufixo}`, email, { nome: "Admin Prospecção", senha: SENHA });
    const login = await page.request.post(`${api}/v1/auth/login`, { data: { email, senha: SENHA } });
    expect(login.ok(), await login.text()).toBeTruthy();
    const headers = { Authorization: `Bearer ${(await login.json()).access_token}` };
    const prospect = await page.request.post(`${api}${base}`, { headers, data: {
      id: randomUUID(), nome: "Mercadinho Vizinho", porte: "P", lat: latitude, lng: longitude + 0.0002,
      foto: "data:image/jpeg;base64,/9j/",
    } });
    expect(prospect.ok(), await prospect.text()).toBeTruthy();
    await page.goto("/campo");
    await abrirMaisDoCampo(page);
    await page.getByRole("link", { name: "Prospecção", exact: true }).click();
    await expect(page.getByRole("link", { name: /Mercadinho Vizinho/ })).toBeVisible();
    const larguras = u.hasTouch ? [page.viewportSize()!.width] : [1920, 1366];
    await emTodasAsLarguras(page, async () => {
      await verificaLayout(page, { navegacao: u.hasTouch ? ".ps-filtros, .ps-topo" : ".ps-topo", minimo: u.hasTouch ? 44 : 28 });
    }, { larguras, altura: u.viewport?.height ?? 1000 });

    await page.getByRole("button", { name: "Nova prospecção" }).click();
    await page.getByLabel("Nome da fachada").fill("Mercadinho Novo");
    await page.getByRole("button", { name: "Continuar", exact: true }).click();
    await page.getByRole("button", { name: "Usar minha localização" }).click();
    await expect(page.getByText(/GPS com precisão de 9 m/)).toBeVisible();
    await page.getByRole("button", { name: "Continuar", exact: true }).click();
    await expect(page.getByText("Já existe uma prospecção perto")).toBeVisible();

    // Sem confirmação, o servidor deve repetir a conferência após o cadastro offline.
    await contexto.setOffline(true);
    await expect(page.getByText(/cadastro fica no aparelho/)).toBeVisible();
    await page.getByRole("button", { name: "Continuar", exact: true }).click();
    await page.getByTestId("prospeccao-arquivo").setInputFiles({ name: "fachada.png", mimeType: "image/png", buffer: png });
    await expect(page.getByAltText("Prévia da foto da fachada")).toBeVisible();
    await page.getByRole("button", { name: "Salvar prospecção" }).click();
    await expect(page.getByText("Salva no aparelho · aguardando sincronização")).toBeVisible();
    await contexto.setOffline(false);
    await expect(page.getByRole("button", { name: "Revisar cadastro" })).toBeVisible({ timeout: 25_000 });
    await page.getByRole("button", { name: "Revisar cadastro" }).click();
    await expect(page.getByLabel("Nome da fachada")).toHaveValue("Mercadinho Novo");
    await page.getByRole("button", { name: "Continuar", exact: true }).click();
    await page.getByRole("button", { name: "Continuar", exact: true }).click();
    await page.getByRole("button", { name: "É outro local, continuar" }).click();
    await page.getByRole("button", { name: "Salvar prospecção" }).click();
    const novo = page.getByRole("link", { name: /Mercadinho Novo/ });
    await expect(novo).toBeVisible({ timeout: 25_000 });
    const url = (await novo.getAttribute("href"))!;
    const id = url.split("/").at(-1)!;
    const lojas = await (await page.request.get(`${api}/v1/lojas`, { headers })).json();
    const grupo = await (await page.request.post(`${api}/v1/grupos-acesso`, { headers, data: {
      nome: "Vendas em campo", permissoes: ["rotas.visitar", "vendas.orcamentos.ver", "vendas.orcamentos.criar", "vendas.vendas.ver", "itens.produtos.ver", "prospeccao.ver", "prospeccao.editar", "cadastros.clientes.ver", "cadastros.clientes.criar"],
    } })).json();
    const vendedorEmail = `vendedor.${sufixo}@nitrous.test`;
    const vendedor = await page.request.post(`${api}/v1/funcionarios`, { headers, data: {
      nome: "Vendedor da rota", email: vendedorEmail, lojas: [lojas[0].id],
      acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA },
    } });
    expect(vendedor.ok(), await vendedor.text()).toBeTruthy();
    const vendedorID = (await vendedor.json()).id;
    await page.goto(`/cadastros/prospeccao/${id}`);
    await page.getByRole("button", { name: "Encaminhar para…" }).click();
    await page.getByLabel("Para o vendedor").selectOption(vendedorID);
    await page.getByRole("button", { name: "Encaminhar", exact: true }).click();
    await expect(page.getByText("Prospecção encaminhada.")).toBeVisible();

    await contexto.clearCookies();
    await page.evaluate(() => localStorage.clear());
    await entrar(page, vendedorEmail, { exato: true });
    await page.waitForURL(/\/(campo)?$/);
    await page.goto("/campo/rota");
    const abrirProspeccao = perfil(info).celular
      ? page.getByRole("link", { name: /Mercadinho Novo/ })
      : page.getByRole("link", { name: "Abrir prospecção" });
    await abrirProspeccao.click();
    await expect(page.getByRole("heading", { name: "Mercadinho Novo" })).toBeVisible();
    await page.getByRole("button", { name: "Registrar visita" }).click();
    await expect(page.getByText("Visita registrada", { exact: true })).toBeVisible();
    await expect(page.getByRole("button", { name: "Excluir", exact: true })).toHaveCount(0);
    await page.getByRole("button", { name: "Converter em cliente" }).click();
    await expect(page.getByText(/CPF ou CNPJ|Tipo de pessoa/).first()).toBeVisible();
  } finally {
    await contexto.close();
  }
});
