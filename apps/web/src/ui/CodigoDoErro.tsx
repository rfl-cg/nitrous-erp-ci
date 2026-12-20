// OBS-08: o código de suporte (id da requisição) de um erro inesperado, com «Copiar». Na loja, pelo celular, a pessoa não abre o
// log: manda o código por mensagem. Sem código não mostra nada; sem área de transferência o código segue na tela para ser selecionado.
import { Copy } from "@phosphor-icons/react";
import { useState } from "react";
import { copiarTexto } from "../lib/copiar";

type Estado = "" | "ok" | "falhou";

/** `codigo` vazio ou ausente: não desenha nada. `rotulo` é o texto antes do código («Código», «Código do erro»). */
export function CodigoDoErro({ codigo, rotulo = "Código" }: { codigo?: string; rotulo?: string }) {
  const [estado, setEstado] = useState<Estado>("");
  if (!codigo) return null;
  const copiar = async () => setEstado((await copiarTexto(codigo)) ? "ok" : "falhou");
  return (
    <div className="codigo-erro" data-testid="codigo-erro">
      <span>{rotulo} <span className="mono" data-testid="codigo-erro-valor">{codigo}</span></span>
      <button type="button" className="btn" onClick={() => void copiar()} aria-label={`Copiar o código do erro ${codigo}`}>
        <Copy className="ic" />
        Copiar
      </button>
      <span className="muted" role="status" aria-live="polite">
        {estado === "ok" ? "Código copiado." : estado === "falhou" ? "Não foi possível copiar: selecione o código e copie." : ""}
      </span>
    </div>
  );
}
