import { expect, type Page } from "@playwright/test";
import { passoDoAssistente } from "./campos";
import { verificaLayout, verificaLayoutAssistente } from "./layout";

// CEL-04: o novo cadastro em etapas tem 7 passos no computador e no tablet (o assistente) e 3 no celular. Os roteiros escrevem o
// passo do assistente; aqui ele vira o do celular.

export type EtapaDoCadastro = "Documento" | "Dados" | "Endereço" | "Contato" | "Crédito e extras" | "Foto e anexos" | "Observações" | "Revisão";

const NO_CELULAR: Record<EtapaDoCadastro, [number, string]> = {
  Documento: [1, "Documento"],
  Dados: [2, "Dados e endereço"],
  Endereço: [2, "Dados e endereço"],
  Contato: [2, "Dados e endereço"],
  "Crédito e extras": [3, "Dados complementares"],
  "Foto e anexos": [3, "Dados complementares"],
  Observações: [3, "Dados complementares"],
  Revisão: [3, "Dados complementares"],
};

export function etapasDoCadastro(pagina: () => Page, celular: () => boolean) {
  const subtitulo = () => pagina().locator(".cad-cel .cel-topo-sub");
  /** O botão que leva adiante: «Próximo»/«Pular» no assistente; o do pé no celular. */
  const proximo = () => (celular() ? pagina().locator(".cad-cel").getByTestId("rodape-tarefa").getByRole("button") : pagina().getByTestId("assistente-proximo"));
  const conferir = async (numero: number, nome: EtapaDoCadastro, total = 7) => {
    if (!celular()) return expect(passoDoAssistente(pagina())).toHaveText(`Etapa ${numero} de ${total}: ${nome}`);
    const [passo, titulo] = NO_CELULAR[nome];
    await expect(subtitulo()).toHaveText(`Etapa ${passo} de 3 · ${titulo}`);
  };
  return {
    proximo,
    conferir,
    /** Adiante até a etapa: no celular, várias do assistente cabem na mesma e não se toca em nada. */
    async avancar(numero: number, nome: EtapaDoCadastro, total = 7) {
      if (!celular() || !(await subtitulo().innerText()).startsWith(`Etapa ${NO_CELULAR[nome][0]} `)) await proximo().click();
      await conferir(numero, nome, total);
    },
    /** «Pular» e «Próximo» são rótulos do assistente; o botão do celular não muda. */
    async rotulo(esperado: RegExp) {
      if (!celular()) await expect(proximo()).toHaveText(esperado);
    },
    /** Não deixa passar: o assistente desliga o «Próximo»; no celular o botão diz o que falta. */
    async travado(falta: string) {
      if (celular()) await expect(proximo()).toHaveText(falta);
      else await expect(proximo()).toBeDisabled();
    },
    async livre() {
      if (celular()) await expect(proximo()).toHaveText("Continuar");
      else await expect(proximo()).toBeEnabled();
    },
    async layout(toque: boolean, opcoes?: { rodape?: boolean }) {
      if (celular()) await verificaLayout(pagina(), { formularios: true, navegacao: ".cad-cel .cel-topo, .cad-cel .cel-rodape" });
      else await verificaLayoutAssistente(pagina(), toque, opcoes);
    },
    /** Sai do cadastro novo: o «Fechar» do assistente ou o «Voltar» da primeira etapa. */
    fechar: () => pagina().getByRole("button", { name: celular() ? "Voltar" : "Fechar", exact: true }),
  };
}
