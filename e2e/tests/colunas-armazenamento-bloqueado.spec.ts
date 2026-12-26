import { expect, test } from "@playwright/test";
import { cadastrarEmpresa, emailUnico } from "./helpers/empresa";

// ROB-15: com o armazenamento do navegador bloqueado (aba privada, política da empresa), as listas que guardam as
// colunas escolhidas abrem com as colunas padrão e sem a tela de erro (ROB-17 acrescentou Boletos e a tabela de lojas).

const LISTAS = [
  { rota: "/cadastros/clientes", titulo: "Clientes" },
  { rota: "/itens/produtos", titulo: "Produtos" },
  { rota: "/vendas", titulo: "Vendas" },
  { rota: "/fiscal/nfe", titulo: "NF-e" },
  { rota: "/fiscal/nfce", titulo: "Notas do consumidor" },
  { rota: "/financeiro/boletos", titulo: "Boletos emitidos" }, // ROB-17; MENU-62: o título é o nome do menu
  { rota: "/configuracoes/lojas", titulo: "Lojas" }, // ROB-17
];

test("listas abrem com as colunas padrão quando o armazenamento está bloqueado", async ({ page }, info) => {
  await cadastrarEmpresa(page, "Colunas Bloq", emailUnico("colunas.bloq", info));
  // Daqui em diante toda leitura e gravação do localStorage lança, como no Safari em aba privada antigo.
  await page.addInitScript(() => {
    const lanca = () => { throw new DOMException("bloqueado", "SecurityError"); };
    Storage.prototype.getItem = lanca;
    Storage.prototype.setItem = lanca;
    Storage.prototype.removeItem = lanca;
  });
  for (const { rota, titulo } of LISTAS) {
    await page.goto(rota);
    await expect(page.getByRole("heading", { level: 1 })).toContainText(titulo);
    await expect(page.getByText("Esta tela encontrou um erro")).toHaveCount(0);
  }
  // Escolher colunas com o armazenamento bloqueado também não derruba a tela: a escolha só vale até sair dela.
  // Vale em qualquer largura (sem depender do nome do perfil): o botão «Gerenciar colunas» existe no computador e no toque.
  await page.goto("/configuracoes/lojas");
  await page.getByRole("button", { name: "Gerenciar colunas" }).click();
  await page.getByRole("checkbox").first().click();
  await expect(page.getByText("Esta tela encontrou um erro")).toHaveCount(0);
});
