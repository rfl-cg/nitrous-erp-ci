import { ApiError } from "@nitrous/api-client";
import { ehStatus, statusDe } from "../lib/erro";
import { useState } from "react";
import { session } from "../lib/session";
import { Field, Modal, useToast } from "../ui/ui";
import { SenhaInput } from "../ui/SenhaInput";

const vazio = { atual: "", nova: "", confirmar: "" };

/** Modal "Trocar senha" do menu da conta: senha atual, nova e confirmação. */
export function TrocarSenha({ open, onClose }: { open: boolean; onClose: () => void }) {
  const toast = useToast();
  const [f, setF] = useState(vazio);
  const [erros, setErros] = useState<Record<string, string>>({});
  const [erro, setErro] = useState("");
  const [enviando, setEnviando] = useState(false);
  const set = (k: keyof typeof vazio) => (e: React.ChangeEvent<HTMLInputElement>) => setF({ ...f, [k]: e.target.value });

  const fechar = () => {
    setF(vazio);
    setErros({});
    setErro("");
    onClose();
  };

  const enviar = async () => {
    setErro("");
    const novos: Record<string, string> = {};
    if (!f.atual) novos.atual = "Informe a senha atual.";
    if (f.nova.length < 8) novos.nova = "Use pelo menos 8 caracteres.";
    else if (f.nova === f.atual) novos.nova = "A nova senha precisa ser diferente da atual.";
    if (f.confirmar !== f.nova) novos.confirmar = "A confirmação não é igual à nova senha.";
    setErros(novos);
    if (Object.keys(novos).length) return;
    setEnviando(true);
    try {
      await session.trocarSenha(f.atual, f.nova);
      toast("Senha alterada. Os outros aparelhos precisarão entrar novamente.");
      fechar();
    } catch (e) {
      if (ehStatus(e, 429)) setErro("Muitas tentativas com a senha atual. Aguarde alguns minutos e tente novamente.");
      else if (ehStatus(e, 422)) {
        const campos = e.fields;
        setErros({ ...(campos.senha_atual && { atual: campos.senha_atual }), ...(campos.senha_nova && { nova: campos.senha_nova }) });
        if (!campos.senha_atual && !campos.senha_nova) setErro(e.message);
      } else if (e instanceof ApiError && statusDe(e) !== 401) setErro(e.message);
      else setErro("Sua sessão expirou. Entre novamente para alterar a senha.");
    } finally {
      setEnviando(false);
    }
  };

  return (
    <Modal
      open={open}
      onClose={fechar}
      title="Alterar senha"
      footer={
        <>
          <button className="btn ghost" onClick={fechar} type="button">
            Cancelar
          </button>
          <button className="btn primary" onClick={enviar} disabled={enviando} data-testid="senha-salvar">
            {enviando ? "Salvando…" : "Alterar senha"}
          </button>
        </>
      }
    >
      <form onSubmit={(e) => (e.preventDefault(), enviar())} className="fgrid">
        {erro && (
          <div className="alert" role="alert">
            {erro}
          </div>
        )}
        <Field label="Senha atual" error={erros.atual}>
          <SenhaInput autoFocus autoComplete="current-password" value={f.atual} onChange={set("atual")} data-testid="senha-atual" />
        </Field>
        <Field label="Nova senha" error={erros.nova} hint="Pelo menos 8 caracteres.">
          <SenhaInput autoComplete="new-password" value={f.nova} onChange={set("nova")} data-testid="senha-nova" />
        </Field>
        <Field label="Confirmar nova senha" error={erros.confirmar}>
          <SenhaInput autoComplete="new-password" value={f.confirmar} onChange={set("confirmar")} data-testid="senha-confirmar" />
        </Field>
        <button hidden type="submit" />
      </form>
    </Modal>
  );
}
