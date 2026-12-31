import { expect, test } from "@playwright/test";
import { cadastrarEmpresa, emailUnico, SENHA } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";
import { abrirParte } from "./helpers/cadastro";

// IBGE-01: autocompletar da cidade pela tabela do IBGE e código do município gravado no endereço. Roda em todos os perfis (mobile-*.spec.ts).

test("cidade com autocompletar do IBGE grava o código do município", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const email = emailUnico("ibge", info);
  await cadastrarEmpresa(page, "Empresa IBGE", email, { nome: "Admin IBGE" });
  const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  expect(login.ok()).toBeTruthy();
  const headers = { Authorization: `Bearer ${(await login.json()).access_token}` };

  // o servidor já preenche o código ao gravar pela cidade e UF (sem acento nem caixa)
  const criado = await page.request.post("/v1/clientes", {
    headers,
    data: { tipo_pessoa: "PF", nome: "Cliente IBGE", enderecos: [{ principal: true, logradouro: "Rua A", cidade: "salvador", uf: "BA" }] },
  });
  expect(criado.ok(), await criado.text()).toBeTruthy();
  const cliente = await criado.json();
  expect(cliente.enderecos[0].codigo_ibge).toBe("2927408");

  // na tela: digitar parte do nome mostra os municípios do estado; escolher grava cidade, UF e código
  await page.goto(`/cadastros/clientes/${cliente.id}/editar`);
  await abrirParte(page, "Endereços"); // CEL-04: no celular o formulário é por partes
  const cidade = page.getByRole("combobox", { name: "Cidade", exact: true });
  await expect(cidade).toHaveValue("salvador");
  await cidade.fill("Feira de Sant");
  const lista = page.locator("datalist option[value='Feira de Santana']");
  await expect(lista).toHaveCount(1);
  await cidade.fill("Feira de Santana");
  await page.getByRole("button", { name: /^Salvar cliente/ }).click();
  await expect(page.getByText(/salvo|atualizado/i).first()).toBeVisible();
  await expect
    .poll(async () => {
      const r = await page.request.get(`/v1/clientes/${cliente.id}`, { headers });
      return (await r.json()).enderecos[0].codigo_ibge;
    })
    .toBe("2910800");

  // a busca da API (usada pelo autocompletar) responde sem acento nem caixa
  const busca = await page.request.get("/v1/consultas/municipios?uf=SP&q=sao%20paulo&limite=1", { headers });
  expect((await busca.json())[0].codigo).toBe("3550308");
});
