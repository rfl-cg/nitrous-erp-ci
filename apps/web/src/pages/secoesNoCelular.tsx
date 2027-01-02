// CEL-17B: o que as seções de Configurações fazem a mais no celular. O alto da seção é o do `Head` (CEL-17A, `configCabeca`).
import { createContext, useCallback, useContext, useEffect, useId, useState, type ReactNode } from "react";
import { useModoUI } from "../shell/modo-ui";
import { useSaidaSegura } from "../lib/saida-segura";
import { useConfirm } from "../ui/ui";

export const useNoCelular = () => useModoUI() === "celular";

function Guarda({ sujo }: { sujo: boolean }) {
  return useSaidaSegura(sujo).node;
}

/** Com alteração não salva, sair da seção pergunta antes: o gesto de voltar do celular é fácil de disparar sem querer. */
export function SemSalvarNoCelular({ sujo }: { sujo: boolean }) {
  return useNoCelular() ? <Guarda sujo={sujo} /> : null;
}

const Marcar = createContext<(id: string, sujo: boolean) => void>(() => {});

/** Seção com vários formulários (um cartão por canal ou modelo): uma guarda só, para não perguntar duas vezes. */
export function GuardaDaSecao({ children }: { children: ReactNode }) {
  const [sujos, setSujos] = useState<string[]>([]);
  const marcar = useCallback((id: string, sujo: boolean) => setSujos((l) => (l.includes(id) === sujo ? l : sujo ? [...l, id] : l.filter((x) => x !== id))), []);
  return (
    <Marcar.Provider value={marcar}>
      {children}
      <SemSalvarNoCelular sujo={sujos.length > 0} />
    </Marcar.Provider>
  );
}

/** Um formulário dentro de `GuardaDaSecao` diz se tem alteração não salva. Fora dela não faz nada. */
export function useMarcarSujo(sujo: boolean) {
  const marcar = useContext(Marcar);
  const id = useId();
  useEffect(() => {
    marcar(id, sujo);
    return () => marcar(id, false);
  }, [id, sujo, marcar]);
}

/**
 * Ação que sai do sistema (mensagem, e-mail, entrega) ou muda acesso e alçada: no celular pergunta antes, porque o toque sem
 * querer é fácil. No computador e no tablet responde «sim» sem perguntar, como sempre. A pergunta diz quem é afetado.
 * Renderize `node`.
 */
export function usePerguntaNoCelular() {
  const { confirm, node } = useConfirm();
  const celular = useNoCelular();
  const perguntar = async (titulo: string, texto: string, acao: string) => !celular || confirm(titulo, texto, acao, false, "Cancelar", true);
  return { perguntar, node, celular };
}

/** Quem uma regra de acesso alcança, para a pergunta («a empresa toda», «a loja Centro», «o grupo Vendas», o nome da pessoa). */
export const quemRecebe = (tipo: string, nome?: string) =>
  tipo === "empresa" ? "todas as pessoas da empresa" : tipo === "loja" ? `as pessoas da loja ${nome ?? ""}` : tipo === "grupo" ? `as pessoas do grupo ${nome ?? ""}` : (nome ?? "esta pessoa");
