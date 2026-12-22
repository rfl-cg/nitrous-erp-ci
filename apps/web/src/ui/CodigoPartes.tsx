import { msgErroLocal } from "../lib/erro";
// Peças dos códigos por WhatsApp ou e-mail: contagem do reenvio, mensagens de erro e o texto de «por onde foi». Usadas pela janela do
// celular, pela verificação em duas etapas, pela entrada e pelo «Esqueci a senha».
import { ApiError } from "@nitrous/api-client";
import { useAgora } from "../lib/agora";
import { esperaDe } from "../lib/espera-codigo";
import { useState } from "react";

/**
 * Contagem regressiva em segundos (para o reenvio do código). `iniciar(n)` recomeça.
 * O relógio é o `useAgora`, ligado só enquanto falta tempo; um «agora» antigo (de antes de ligar) só pode deixar o valor maior,
 * então `n` limita o primeiro quadro e o tique de 500 ms nunca precisa ser esperado para o número sair certo.
 */
export function useContagem(): [number, (n: number) => void] {
  const [prazo, setPrazo] = useState({ fim: 0, n: 0 });
  const ativo = prazo.fim > Date.now();
  const agora = useAgora(500, ativo);
  const restante = ativo ? Math.min(prazo.n, Math.max(0, Math.ceil((prazo.fim - agora) / 1000))) : 0; // parado, o prazo já passou (ou nunca começou)
  return [restante, (n: number) => setPrazo({ fim: Date.now() + n * 1000, n })];
}

/** Linha «Não chegou? Reenviar» com a espera do servidor. */
export function ReenvioCodigo({ restante, ocupado, onReenviar }: { restante: number; ocupado?: boolean; onReenviar: () => void }) {
  return (
    <div className="whatsapp-reenvio">
      <span>{restante > 0 ? `Você pode pedir outro código em ${restante} s.` : "Não chegou?"}</span>
      <button type="button" className="btn sm" disabled={restante > 0 || ocupado} onClick={onReenviar} data-testid="codigo-reenviar">
        Enviar de novo
      </button>
    </div>
  );
}

/** Mensagem de uma chamada de código recusada: campo `codigo`, `numero`, `senha_atual` ou a mensagem geral. */
export function mensagemCodigo(e: unknown): string {
  if (e instanceof ApiError) {
    const f = e.fields;
    return f.codigo ?? f.numero ?? f.senha_atual ?? f.senha ?? e.message;
  }
  return msgErroLocal(e, "Não foi possível agora. Tente de novo.");
}

export { esperaDe };

/** Diz à pessoa por onde o código foi (e, na reserva, que o WhatsApp não saiu e foi por e-mail). */
export function textoEnvio(r: { canal: string; destino: string; reserva: boolean }): string {
  const onde = r.canal === "whatsapp" ? "por WhatsApp para" : "por e-mail para";
  return r.reserva ? `Não conseguimos enviar pelo WhatsApp agora, então mandamos o código por e-mail para ${r.destino}.` : `Enviamos o código ${onde} ${r.destino}.`;
}
