import { useEffect, useRef } from "react";
import { useBlocker, useRouter } from "@tanstack/react-router";
import { useConfirm } from "../ui/ui";
import { historicoAssentado } from "../ui/layers";

/** O aviso de dados não salvos, também usado pelo «Recarregar» da troca de loja. */
export const TITULO_SEM_SALVAR = "Sair sem salvar?";
export const TEXTO_SEM_SALVAR = "O que você digitou nesta tela vai ser perdido.";

// Quem já respondeu à pergunta do sistema não ouve a do navegador em seguida. Voltar a digitar religa a guarda.
let dispensada = false;
export const dispensarAvisoDoNavegador = () => {
  dispensada = true;
  window.addEventListener("input", () => { dispensada = false; }, { once: true, capture: true });
};

// Espera o próximo popstate (o roteador devolvendo a entrada do formulário), com teto para não travar se ele não vier.
const proximoPopstate = () =>
  new Promise<void>((ok) => {
    const fim = () => { window.removeEventListener("popstate", fim); clearTimeout(t); ok(); };
    const t = setTimeout(fim, 1000);
    window.addEventListener("popstate", fim);
  });

// ROB-21: formulário longo com o que foi digitado e ainda não salvo. Com `sujo` verdadeiro, pergunta antes de sair
// (rota interna, botão voltar do navegador ou do celular) e liga o aviso nativo do navegador (F5, fechar a aba).
// Chame `liberar()` logo antes da navegação do próprio «Salvar»: ela não pergunta. Renderize `node` junto do formulário.
// Quem troca de passo sem mudar de rota (assistente) ou grava algo antes de navegar pergunta com `confirmar()`: verdadeiro =
// pode descartar (também quando não há nada digitado).
// Toda ação nova que confirma e depois navega (`if (await confirm(...)) nav(...)`, ex.: excluir) também chama `saida.liberar()` antes do `nav()`.
export function useSaidaSegura(sujo: boolean) {
  const { confirm, node } = useConfirm();
  const router = useRouter();
  const livre = useRef(false);
  const ativo = useRef(sujo);
  ativo.current = sujo;
  const perguntar = useRef(confirm);
  perguntar.current = confirm;

  const pergunta = () => perguntar.current(TITULO_SEM_SALVAR, TEXTO_SEM_SALVAR, "Sair sem salvar", true, "Continuar editando");

  useEffect(() => {
    livre.current = false; // voltou a editar (ex.: «Salvar e novo» limpou o formulário)
  }, [sujo]);

  useBlocker({
    shouldBlockFn: async ({ current, next, action }) => {
      if (livre.current || !ativo.current) return false;
      if (current.pathname === next.pathname) return false; // só mudou a busca (?completo, abas): a tela é a mesma
      if (action === "PUSH" || action === "REPLACE") {
        const sair = await pergunta();
        if (!sair) return true;
        livre.current = true;
        await historicoAssentado(); // no toque a pergunta é uma folha com entrada no histórico: ela sai antes de a rota mudar
        return false;
      }
      // Voltar/avançar do navegador (o gesto de voltar do Android): o navegador já está na outra entrada. Perguntar agora
      // abriria a folha do toque por cima dela, e a entrada que a folha empilha apagaria a do formulário. Então bloqueia na
      // hora (o roteador devolve a entrada do formulário), pergunta depois e, com «Sair sem salvar», refaz o mesmo passo.
      const passo = ((window.history.state?.__TSR_index as number | undefined) ?? 0) - ((router.history.location.state.__TSR_index as number | undefined) ?? 0);
      void proximoPopstate().then(async () => {
        const sair = await pergunta();
        if (!sair) return;
        livre.current = true;
        await historicoAssentado();
        router.history.go(passo || -1);
      });
      return true;
    },
    enableBeforeUnload: () => ativo.current && !livre.current && !dispensada,
  });

  const confirmar = async () => {
    if (!ativo.current) return true;
    const sair = await pergunta();
    if (sair) await historicoAssentado();
    return sair;
  };

  return { node, liberar: () => { livre.current = true; }, confirmar };
}
