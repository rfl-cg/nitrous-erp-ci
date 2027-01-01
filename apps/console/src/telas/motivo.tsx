import { useState, type ReactNode } from "react";
import { msgErro } from "../api";
import { Camada } from "../ui";

/** Confirmação de uma ação do console: o motivo (mínimo de 10 caracteres) é obrigatório e vai para a auditoria. */
export function ModalMotivo({ id, titulo, texto, botao, perigo, campos, valido = true, aoInvalidar, aoConfirmar, fechar }: {
  id: string; titulo: string; texto?: ReactNode; botao: string; perigo?: boolean; campos?: ReactNode; valido?: boolean;
  /** Chamado quando a pessoa confirma com um dos `campos` inválido: quem chama mostra o erro no campo e leva o foco até ele. */
  aoInvalidar?: () => void;
  aoConfirmar: (motivo: string) => Promise<void>; fechar: () => void;
}) {
  const [motivo, setMotivo] = useState("");
  const [erro, setErro] = useState("");
  const [ocupado, setOcupado] = useState(false);
  const [tentou, setTentou] = useState(false);
  const curto = motivo.trim().length < 10;
  async function confirmar() {
    setTentou(true);
    if (!valido) aoInvalidar?.();
    if (curto || !valido) return;
    setOcupado(true);
    setErro("");
    try {
      await aoConfirmar(motivo.trim());
    } catch (e) {
      setErro(msgErro(e, "Não foi possível concluir."));
    } finally {
      setOcupado(false);
    }
  }
  return (
    <Camada aberta tipo="modal" fechar={fechar} rotuloId={id}>
      <h2 id={id}>{titulo}</h2>
      {texto ? <p>{texto}</p> : null}
      <div style={{ display: "grid", gap: 10 }}>
        {campos}
        <label className="field">Motivo (obrigatório, mín. 10 caracteres)<textarea className="ta" data-foco maxLength={300} value={motivo} onChange={(e) => setMotivo(e.target.value)} /></label>
      </div>
      <div className="hint" style={tentou && (curto || !valido) ? { color: "var(--danger)" } : undefined}>
        {tentou && curto ? "Informe o motivo, com pelo menos 10 caracteres." : tentou && !valido ? "Confira os campos acima." : "A ação é registrada na auditoria."}
      </div>
      {erro ? <div className="form-err" role="alert" style={{ marginTop: 8 }}>{erro}</div> : null}
      <div className="foot">
        <button className="btn" onClick={fechar}>Cancelar</button>
        <button className={`btn ${perigo ? "danger" : "primary"}`} aria-busy={ocupado} disabled={ocupado} onClick={confirmar}>{botao}</button>
      </div>
    </Camada>
  );
}
