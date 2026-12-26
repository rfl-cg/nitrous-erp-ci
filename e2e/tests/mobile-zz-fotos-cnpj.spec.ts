import { expect, test, type Page } from "@playwright/test";
import { cadastrarEmpresa, emailUnico, SENHA } from "./helpers/empresa";
import { respostaProblema } from "./helpers/falhar-rota";
import { aplicarTema, semRolagemLateral } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";

const A = "50200200000166";
const B = "50200300000192";
const C = "50200400000119";
const receita = (cnpj: string) => ({
  cnpj, razao_social: "COMERCIAL DE MATERIAIS DE CONSTRUCAO E ACABAMENTOS DO RECONCAVO BAIANO LTDA", nome_fantasia: "LOJA RECONCAVO", situacao: "ATIVA", cnae: "4761003", email: "", telefone: "",
  endereco: { cep: "40020000", logradouro: "RUA DA ALFANDEGA", numero: "120", complemento: "", bairro: "COMERCIO", cidade: "Salvador", uf: "BA", codigo_ibge: "2927408" },
});

test("fotos", async ({ page }) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const info = test.info();
  await page.context().route("**/v1/consultas/cnpj/*", (r) => {
    const cnpj = new URL(r.request().url()).pathname.split("/").pop()!;
    if (cnpj === C) return r.fulfill(respostaProblema(404, "Não encontrado", { type: null, detail: "Cadastro não encontrado." }));
    return r.fulfill({ json: receita(cnpj) });
  });
  const email = emailUnico("fotos62", info);
  await cadastrarEmpresa(page, "Fotos", email);
  const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  const h = { Authorization: `Bearer ${(await login.json()).access_token}` };
  await page.request.post("/v1/lojas", { headers: h, data: { nome: "Loja Matriz do Recôncavo Baiano", cnpj: A } });
  const cli = await (await page.request.post("/v1/clientes", { headers: h, data: { tipo_pessoa: "PJ", nome: "Gravado", razao_social: "Gravado Ltda" } })).json();

  await page.emulateMedia({ reducedMotion: "reduce" });
  const larguras = info.project.name === "desktop" ? [1920, 1366] : [page.viewportSize()!.width]; // toque:ok fotos temporárias
  for (const w of larguras) { // roteiro:larguras:ok fotos temporárias
    if (info.project.name === "desktop") await page.setViewportSize({ width: w, height: w === 1920 ? 1080 : 768 }); // toque:ok fotos temporárias
    for (const tema of ["light", "dark"] as const) {
      const foto = async (nome: string) => {
        await page.emulateMedia({ reducedMotion: "reduce", colorScheme: tema });
        await aplicarTema(page, tema);
        await semRolagemLateral(page, { mensagem: `${nome} ${w} ${tema}` });
        await info.attach(`${info.project.name}-${w}-${tema}-${nome}`, { body: await page.screenshot({ animations: "disabled" }), contentType: "image/png" });
      };
      await page.goto("/configuracoes/lojas");
      await aplicarTema(page, tema);
      await page.getByRole("button", { name: "Nova loja", exact: true }).click();
      const janela = page.getByRole("dialog", { name: "Nova loja" });
      const cnpj = janela.getByLabel("CNPJ", { exact: true });
      await cnpj.fill(A);
      await expect(janela.getByTestId("nl-repetida")).toBeVisible();
      await foto("repetida");
      await cnpj.evaluate((el, t) => {
        const dados = new DataTransfer();
        dados.setData("text", t);
        el.dispatchEvent(new ClipboardEvent("paste", { clipboardData: dados, bubbles: true, cancelable: true }));
      }, `${B}\n${C}`);
      await expect(janela.getByTestId("nl-item").nth(2)).toContainText("não encontrado");
      await foto("lista");
      await janela.getByRole("button", { name: "Cancelar", exact: true }).click();
      await expect(page.getByRole("dialog", { name: "Descartar a lista?" })).toBeVisible();
      await foto("descartar");
      await page.goto(`/cadastros/clientes/${cli.id}/editar`);
      await aplicarTema(page, tema);
      await page.getByTestId("documento").fill(B);
      await expect(page.getByTestId("cnpj-status")).toContainText("mantidos");
      await page.getByTestId("cnpj-status").scrollIntoViewIfNeeded();
      await foto("mantidos");
    }
  }
  throw new Error("de propósito: só assim o espelho guarda as fotos");
});
