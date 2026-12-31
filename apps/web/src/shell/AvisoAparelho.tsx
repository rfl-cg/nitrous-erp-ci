import "./aviso-aparelho.css";
import { ShieldWarning } from "@phosphor-icons/react";
import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { msgErro } from "../lib/erro";
import { api, session } from "../lib/session";
import { Field, Input, useToast } from "../ui/ui";
import { useAcaoUnica } from "../ui/useAcaoUnica";

// PERM-20: aparelho ainda não confiável numa empresa que exige. A sessão só consulta; um administrador confia no aparelho ou, se a regra
// do grupo permite, a própria pessoa prova com o código da verificação em duas etapas.
export default function AvisoAparelho({ confirmavel }: { confirmavel: boolean }) {
  const toast = useToast();
  const qc = useQueryClient();
  const [codigo, setCodigo] = useState("");
  const [erro, setErro] = useState("");

  // o token novo sai sem a restrição e o «quem sou eu» é relido
  async function atualizar() {
    await session.renovar();
    await qc.invalidateQueries();
  }
  const { executar: confirmar, ocupado: confirmando } = useAcaoUnica(async () => {
    setErro("");
    try {
      await api.call(api.client.POST("/eu/aparelho/confiar", { body: { codigo: codigo.trim() } }));
      await atualizar();
      toast("Aparelho confiável.");
    } catch (e) {
      setErro(msgErro(e, "Não foi possível confirmar o aparelho."));
    }
  });
  const { executar: conferir, ocupado: conferindo } = useAcaoUnica(async () => {
    setErro("");
    try {
      await atualizar();
    } catch (e) {
      setErro(msgErro(e, "Não foi possível atualizar a sessão."));
    }
  });

  return (
    <section className="aviso-aparelho" role="status" data-testid="aviso-aparelho">
      <ShieldWarning size={22} aria-hidden="true" />
      <div className="aviso-aparelho-txt">
        <b>Aparelho ainda não confiável</b>
        <p>Neste aparelho o acesso é apenas para consulta. Solicite a um administrador que confie neste aparelho{confirmavel ? " ou confirme com o seu código" : ""}.</p>
        {confirmavel && (
          <form className="aviso-aparelho-form" onSubmit={(e) => { e.preventDefault(); void confirmar(); }}>
            <Field label="Código da verificação em duas etapas">
              <Input value={codigo} inputMode="numeric" autoComplete="one-time-code" maxLength={64} onChange={(e) => setCodigo(e.target.value)} data-testid="aparelho-codigo" />
            </Field>
            <button className="btn primary" type="submit" disabled={confirmando || codigo.trim().length < 6} aria-busy={confirmando}>Confirmar aparelho</button>
          </form>
        )}
        {erro && <p className="aviso-aparelho-erro" role="alert">{erro}</p>}
      </div>
      <button className="btn" type="button" disabled={conferindo} aria-busy={conferindo} onClick={() => void conferir()}>Verificar novamente</button>
    </section>
  );
}
