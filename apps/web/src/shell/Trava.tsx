import { LockSimple } from "@phosphor-icons/react";
import "./trava.css";

export const NAO_INCLUIDO = "não incluído no plano";

/** SAAS-03: a marca da entrada do menu cujo serviço não está no plano: cadeado e o mesmo aviso para o leitor de tela. */
export function Trava() {
  return (
    <>
      <LockSimple className="ic trava" weight="bold" aria-hidden="true" data-testid="trava-servico" />
      <span className="sr-only">, {NAO_INCLUIDO}</span>
    </>
  );
}
