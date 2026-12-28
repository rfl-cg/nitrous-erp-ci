import { copiarTexto } from "../lib/copiar";
import { useCopiado } from "./IconSwap";
import { useToast } from "./ui";

export type OpcoesCopia = {
  /** Aviso de sucesso (padrão «Copiado.»). */
  ok?: string;
  /** Aviso de falha. */
  falha?: string;
  /** Se a falha aparece como erro (vermelho). Padrão: sim. */
  erro?: boolean;
};

/**
 * Copiar com aviso e troca de ícone (IconSwap). Use `copiado` para alternar o ícone do botão.
 * Quem não mostra o ícone pode ignorar `copiado`.
 */
export function useCopiar() {
  const toast = useToast();
  const [copiado, marcar] = useCopiado();
  const copiar = async (texto: string, { ok = "Copiado.", falha = "Não foi possível copiar. Selecione o texto e copie com Ctrl+C.", erro = true }: OpcoesCopia = {}) => {
    const feito = await copiarTexto(texto);
    if (feito) {
      marcar();
      toast(ok);
    } else {
      toast(falha, erro ? "erro" : "ok");
    }
    return feito;
  };
  return [copiar, copiado] as const;
}
