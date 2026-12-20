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
