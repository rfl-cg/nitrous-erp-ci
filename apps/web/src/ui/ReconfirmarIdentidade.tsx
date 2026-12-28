import { ApiError } from "@nitrous/api-client";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { duasEtapas } from "../lib/duas-etapas";
import { errosDeCampos, msgErroSimples } from "../lib/erro";
import { Field, Input, Modal } from "./ui";
import { SenhaInput } from "./SenhaInput";
import "./reconfirmar.css";

// A janela única de «confirme que é você»: pede a senha (e o código da verificação em duas etapas, se ligada) antes de uma ação sensível.
// Dois usos, o mesmo componente (PERM-19, regra 8: nada duplicado):
//  - legado (EXP-01, exportar os dados da empresa): sem `metodos`; pede a senha sempre e o código quando a pessoa tem segundo fator;
//  - desafio (PERM-19, ação perigosa): `metodos` vem do 403 «confirmacao-necessaria»; a pessoa prova por UM deles (senha, código enviado,
//    aplicativo ou o código de gerente de outra pessoa) e a tela devolve a prova que repete a requisição (shell/ConfirmacaoReforcada.tsx).

export type MetodoConfirmacao = "senha" | "codigo" | "app" | "segunda_pessoa";
export type CorpoReconfirmar = { senha?: string; codigo?: string; metodo?: "app" | "enviado" | MetodoConfirmacao };
/** O corpo da reconfirmação de sempre (senha + código opcional): o formato das rotas da exportação (EXP-01). */
export function corpoDeSenha(c: CorpoReconfirmar): { senha: string; codigo?: string; metodo?: "app" | "enviado" } {
  return { senha: c.senha ?? "", codigo: c.codigo, metodo: c.metodo === "app" || c.metodo === "enviado" ? c.metodo : undefined };
}
type Estado2fa = { ativada: boolean; codigo_ativo: boolean };

const ROTULO: Record<MetodoConfirmacao, string> = {
  senha: "Usar a senha",
  codigo: "Receber um código por mensagem",
  app: "Usar o aplicativo autenticador",
  segunda_pessoa: "Código de gerente de outra pessoa",
};

export function ReconfirmarIdentidade({ titulo, acao, fechar, enviar, aoConcluir, metodos, texto, prefixo = "exp" }: {
  titulo: string;
  acao: string;
  fechar: () => void;
  enviar: (c: CorpoReconfirmar) => Promise<unknown>;
  aoConcluir: (r: unknown) => void;
  /** Os métodos do desafio (PERM-19). Ausente = a reconfirmação de sempre (senha + código se houver segundo fator). */
  metodos?: MetodoConfirmacao[];
  /** O motivo, em uma frase (o detalhe do 403). */
  texto?: string;
  /** Prefixo dos data-testid (`exp-…` na exportação, `conf-…` na confirmação reforçada). */
  prefixo?: string;
}) {
  const desafio = metodos !== undefined;
  const [senha, setSenha] = useState("");
  const [codigo, setCodigo] = useState("");
  const [metodo, setMetodo] = useState<"app" | "enviado" | null>(null);
  const [escolhido, setEscolhido] = useState<MetodoConfirmacao | null>(null);
  const [aviso, setAviso] = useState("");
  const [erros, setErros] = useState<Record<string, string>>({});
  const [enviando, setEnviando] = useState(false);
  // erro-silencioso: sem o estado do 2FA o campo de código some, mas o servidor exige o código e devolve o erro no próprio formulário
  const f2 = useQuery({ queryKey: ["2fa-estado"], queryFn: () => duasEtapas.estado() as Promise<Estado2fa>, enabled: !desafio });
  const temApp = !!f2.data?.ativada;
  const temEnviado = !!f2.data?.codigo_ativo;
  const exigeCodigo = temApp || temEnviado;
  const via = metodo ?? (temApp ? "app" : "enviado");
  const atual: MetodoConfirmacao | null = desafio ? (escolhido && metodos.includes(escolhido) ? escolhido : (metodos[0] ?? null)) : null;
  const pedeSenha = desafio ? atual === "senha" : true;
  const pedeCodigo = desafio ? atual !== null && atual !== "senha" : exigeCodigo;

  async function pedirCodigo() {
    setErros({});
    try {
      const r = (await duasEtapas.enviarCodigo()) as { destino?: string };
      if (desafio) setEscolhido("codigo");
      else setMetodo("enviado");
      setAviso(`Enviamos um código${r.destino ? ` para ${r.destino}` : ""}. Digite-o abaixo.`);
    } catch (e) {
      setErros({ geral: msgErroSimples(e, "Não foi possível enviar o código.") });
    }
  }
  function escolher(m: MetodoConfirmacao) {
    setEscolhido(m);
    setCodigo("");
    setAviso("");
    setErros({});
  }
  async function confirmar(ev: React.FormEvent) {
    ev.preventDefault();
    setErros({});
    setEnviando(true);
    try {
      let corpo: CorpoReconfirmar;
      if (desafio) corpo = atual === "senha" ? { metodo: "senha", senha } : { metodo: atual ?? undefined, codigo };
      else corpo = { senha, codigo: codigo || undefined, metodo: exigeCodigo ? via : undefined };
      aoConcluir(await enviar(corpo));
    } catch (e) {
      if (e instanceof ApiError) setErros(errosDeCampos(e, "geral"));
      else setErros({ geral: "Não foi possível concluir." });
    } finally {
      setEnviando(false);
    }
  }

  // PERM-19: nenhum método para esta pessoa (ação que pede aplicativo ou código e ela não tem segundo fator): não há o que digitar
  if (desafio && atual === null) {
    return (
      <Modal open onClose={fechar} title={titulo}>
        <div className="auth-form" data-testid={`${prefixo}-form`}>
          <p className="muted" data-testid={`${prefixo}-sem-metodo`}>
            {texto ? `${texto} ` : ""}Esta ação exige a verificação em duas etapas, que ainda não está ativada na sua conta. Ative-a no menu da conta e tente novamente.
          </p>
          <div className="exp-acoes">
            <button type="button" className="btn primary" onClick={fechar} data-testid={`${prefixo}-fechar`}>Entendi</button>
          </div>
        </div>
      </Modal>
    );
  }
  return (
    <Modal open onClose={fechar} title={titulo}>
      <form className="auth-form" onSubmit={confirmar} data-testid={`${prefixo}-form`}>
        <p className="muted">{desafio ? (texto ?? "Confirme a sua identidade para continuar.") : "Digite a sua senha para continuar. Esta ação afeta todos os dados da empresa."}</p>
        {pedeSenha && (
          <Field label="Senha atual" error={erros.senha_atual ?? erros.senha}>
            <SenhaInput enterKeyHint="next" autoComplete="current-password" value={senha} onChange={(e) => setSenha(e.target.value)} required autoFocus data-testid={`${prefixo}-senha`} />
          </Field>
        )}
        {pedeCodigo && (
          <Field
            label={desafio ? (atual === "app" ? "Código de duas etapas" : atual === "segunda_pessoa" ? "Código de gerente" : "Código recebido") : via === "app" ? "Código de duas etapas" : "Código recebido"}
            hint={
              desafio
                ? atual === "app"
                  ? "Do aplicativo autenticador, ou um código de recuperação (letras e números)."
                  : atual === "segunda_pessoa"
                    ? "Solicite a outra pessoa com código de gerente que o digite aqui."
                    : aviso || "Solicite o código e digite-o aqui."
                : via === "app"
                  ? "Do aplicativo autenticador, ou um código de recuperação (letras e números)."
                  : aviso || "Solicite o código e digite-o aqui."
            }
            error={erros.codigo}
          >
            <Input type="text" inputMode="text" autoCapitalize="characters" autoCorrect="off" spellCheck={false} autoComplete="one-time-code" value={codigo} onChange={(e) => setCodigo(e.target.value)} required autoFocus={desafio} data-testid={`${prefixo}-codigo`} />
          </Field>
        )}
        {!desafio && exigeCodigo && temEnviado && (
          <div className="exp-metodos">
            <button type="button" className="btn ghost" onClick={pedirCodigo} data-testid={`${prefixo}-enviar-codigo`}>
              Enviar um código por mensagem
            </button>
            {temApp && via === "enviado" && (
              <button type="button" className="btn ghost" onClick={() => { setMetodo("app"); setAviso(""); }}>
                Usar o aplicativo
              </button>
            )}
          </div>
        )}
        {desafio && metodos.length > 1 && (
          <div className="exp-metodos" role="group" aria-label="Forma de confirmação">
            {metodos.filter((m) => m !== atual).map((m) => (
              <button type="button" key={m} className="btn ghost" onClick={() => (m === "codigo" ? (escolher(m), void pedirCodigo()) : escolher(m))} data-testid={`${prefixo}-metodo-${m}`}>
                {ROTULO[m]}
              </button>
            ))}
          </div>
        )}
        {desafio && atual === "codigo" && !aviso && (
          <div className="exp-metodos">
            <button type="button" className="btn ghost" onClick={pedirCodigo} data-testid={`${prefixo}-enviar-codigo`}>
              Enviar um código por mensagem
            </button>
          </div>
        )}
        {erros.geral && <div className="alert" role="alert">{erros.geral}</div>}
        <div className="exp-acoes">
          <button type="button" className="btn ghost" onClick={fechar}>Cancelar</button>
          <button className="btn primary" disabled={enviando || (desafio ? (pedeSenha ? !senha : !codigo) : !senha)} data-testid={`${prefixo}-confirmar`}>{acao}</button>
        </div>
      </form>
    </Modal>
  );
}
