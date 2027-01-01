// Formulário de janela ou folha do Financeiro: o que foi digitado mora no `EstadoDaTela`, com uma chave por registro, para
// sobreviver à troca de vista (aparelho girado, janela estreitada). Salvar e fechar descartam: a abertura seguinte parte do registro.
import { useEstadoDaTela } from "../../lib/estado-da-tela";
import { dispensarAvisoDoNavegador } from "../../lib/saida-segura";
import { acaoDoConflito } from "../../lib/versao-edicao";

/** Como o `useState`, com `limpar` (volta ao começo) e `mudou` (há o que perder ao fechar). */
export function useCampoDaTela<T>(chave: string, inicial: () => T) {
  const [guardado, setGuardado] = useEstadoDaTela<{ v: T } | null>(chave, null);
  const valor = guardado ? guardado.v : inicial();
  const definir = (novo: T | ((atual: T) => T)) =>
    setGuardado((g) => ({ v: typeof novo === "function" ? (novo as (atual: T) => T)(g ? g.v : inicial()) : novo }));
  const limpar = () => setGuardado(null);
  const mudou = !!guardado && JSON.stringify(guardado.v) !== JSON.stringify(inicial());
  return [valor, definir, limpar, mudou] as const;
}

/** As mensagens da gravação recusada: a resposta que chega depois de a vista trocar aparece na vista atual. */
export function useErrosDaTela(chave: string) {
  const [erros, setErros, limpar] = useCampoDaTela<Record<string, string>>(`${chave}:erros`, () => ({}));
  return [erros, setErros, limpar] as const;
}

/** O «Recarregar» do conflito de edição: a pessoa já escolheu descartar o rascunho, e o navegador não pergunta de novo. */
export const conflitoDaJanela = (e: unknown) =>
  acaoDoConflito(e, () => {
    dispensarAvisoDoNavegador();
    window.location.reload();
  });
