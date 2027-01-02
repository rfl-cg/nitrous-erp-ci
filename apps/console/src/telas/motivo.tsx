import type { ReactNode } from "react";
import { ModalForm } from "./planos-form";

/** Confirmação de uma ação do console: o motivo (mínimo de 10 caracteres) é obrigatório e vai para a auditoria. */
export function ModalMotivo({ id, titulo, texto, botao, perigo, campos, valido, aoInvalidar, aoConfirmar, fechar }: {
  id: string; titulo: string; texto?: ReactNode; botao: string; perigo?: boolean; campos?: ReactNode; valido?: boolean;
  /** Chamado quando a pessoa confirma com um dos `campos` inválido: quem chama mostra o erro no campo e leva o foco até ele. */
  aoInvalidar?: () => void;
  aoConfirmar: (motivo: string) => Promise<void>; fechar: () => void;
}) {
  return (
    <ModalForm id={id} titulo={titulo} texto={texto} botao={botao} perigo={perigo} valido={valido} aoInvalidar={aoInvalidar} enviar={aoConfirmar} fechar={fechar} deMotivo semEnter>
      {campos ? () => <div className="pl-cheio" style={{ display: "grid", gap: 10 }}>{campos}</div> : undefined}
    </ModalForm>
  );
}
