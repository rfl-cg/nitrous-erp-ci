import { ApiError } from "@nitrous/api-client";
import { useState, type ReactNode } from "react";
import { Field, Input, Modal } from "./ui";

// Pede o código de gerente (o mesmo do desconto) para uma ação que só o gerente libera. O campo fica dentro de `.f`, que mantém
// 16 px e 44 px de altura no toque. Quem chama confere o código no servidor e decide quando fechar.
export function CodigoGerenteModal({ aberto, titulo, texto, acao, erro, ocupado, aoFechar, aoConfirmar }: {
  aberto: boolean;
  titulo: string;
  texto?: ReactNode;
  acao: string;
  erro?: string;
  ocupado?: boolean;
  aoFechar: () => void;
  aoConfirmar: (codigo: string) => void;
}) {
  const [codigo, setCodigo] = useState("");
  const fechar = () => (setCodigo(""), aoFechar());
  const confirmar = () => codigo.trim() && !ocupado && aoConfirmar(codigo.trim());
  return (
    <Modal
      open={aberto}
      onClose={fechar}
      title={titulo}
      footer={
        <>
          <button className="btn ghost" onClick={fechar}>
            Agora não
          </button>
          <button className="btn primary" onClick={confirmar} disabled={!codigo.trim() || ocupado} data-testid="confirmar-codigo-gerente">
            {acao}
          </button>
        </>
      }
    >
      {texto && (
        <p style={{ margin: "0 0 12px", color: "var(--text-2)" }} data-testid="texto-codigo-gerente">
          {texto}
        </p>
      )}
      <Field label="Código de gerente" error={erro}>
        <Input type="password" value={codigo} onChange={(e) => setCodigo(e.target.value)} onKeyDown={(e) => e.key === "Enter" && confirmar()} autoComplete="off" autoFocus data-testid="codigo-gerente" />
      </Field>
    </Modal>
  );
}

/**
 * Grava e, se o servidor pedir o código de gerente (erro no campo «codigo_gerente»), abre o campo e repete com ele. `comGerente` devolve
 * o resultado da gravação, ou null se a pessoa desistiu; os outros erros seguem para quem chamou. Ponha `node` na tela.
 */
export function useCodigoGerente() {
  const [pedido, setPedido] = useState<{ texto: string; erro?: string; ocupado: boolean; responder: (codigo: string | null) => void } | null>(null);
  const comGerente = async <T,>(gravar: (codigo?: string) => Promise<T>): Promise<T | null> => {
    let codigo: string | undefined;
    let texto = "";
    try {
      for (;;) {
        try {
          return await gravar(codigo);
        } catch (e) {
          const msg = e instanceof ApiError ? e.fields.codigo_gerente : undefined;
          if (!msg) throw e;
          const erro = codigo ? msg : undefined;
          texto ||= msg;
          const resposta = await new Promise<string | null>((responder) => setPedido({ texto, erro, ocupado: false, responder }));
          if (!resposta) return null;
          codigo = resposta;
          setPedido((p) => p && { ...p, ocupado: true });
        }
      }
    } finally {
      setPedido(null);
    }
  };
  const node = pedido && (
    <CodigoGerenteModal aberto titulo="Liberação do gerente" texto={pedido.texto} acao="Liberar" erro={pedido.erro} ocupado={pedido.ocupado} aoFechar={() => pedido.responder(null)} aoConfirmar={pedido.responder} />
  );
  return { comGerente, node, aberto: pedido !== null };
}
