import { msgErroLocal } from "../lib/erro";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { duasEtapas } from "../lib/duas-etapas";
import { api, useMe } from "../lib/session";
import { Aviso, CampoCodigo, mensagemDoCodigo } from "../ui/DuasEtapasPartes";
import { Button, Field, Spinner } from "../ui/ui";

export function OAuthAutorizar() {
  const { data: me } = useMe();
  const [loja, setLoja] = useState("");
  const [erro, setErro] = useState("");
  const [busy, setBusy] = useState(false);
  // YT-04: quem tem a verificação em duas etapas ligada confirma o código antes de «Conectar aplicativo» (chaves de API não passam por aqui)
  const [prova, setProva] = useState("");
  const [codigo, setCodigo] = useState("");
  const [recuperacao, setRecuperacao] = useState(false);
  const [erroCodigo, setErroCodigo] = useState("");
  const q = new URLSearchParams(window.location.search);
  const pedido = {
    client_id: q.get("client_id") ?? "",
    redirect_uri: q.get("redirect_uri") ?? "",
    response_type: q.get("response_type") ?? "",
    code_challenge: q.get("code_challenge") ?? "",
    code_challenge_method: q.get("code_challenge_method") ?? "",
    state: q.get("state") ?? "",
    scope: q.get("scope") ?? "",
    resource: q.get("resource") ?? "",
  };
  // O nome do aplicativo é declarado por ele mesmo; o endereço de retorno é o que identifica quem recebe o acesso.
  let destino = "";
  try {
    destino = new URL(pedido.redirect_uri).host;
  } catch {
    destino = "";
  }
  const info = useQuery({
    queryKey: ["oauth-solicitacao", pedido],
    retry: false,
    queryFn: () =>
      api.call(api.client.POST("/oauth/solicitacao", { body: pedido })),
  });
  async function consentir(permitir: boolean) {
    setBusy(true);
    setErro("");
    try {
      const r = await api.call(
        api.client.POST("/oauth/consentimento", {
          body: { pedido, loja_id: loja || me!.loja_atual.id, permitir, ...(prova && { prova_2fa: prova }) },
        }),
      );
      window.location.assign(r.url);
    } catch (e) {
      setErro(msgErroLocal(e, "Não foi possível autorizar."));
      setBusy(false);
    }
  }
  async function verificar(c = codigo) {
    if (busy) return;
    setBusy(true);
    setErroCodigo("");
    try {
      setProva((await duasEtapas.provaOAuth(c, pedido.client_id, pedido.code_challenge)).prova);
    } catch (e) {
      setErroCodigo(mensagemDoCodigo(e));
      setCodigo("");
    } finally {
      setBusy(false);
    }
  }
  const pedeCodigo = !!me?.duas_etapas && !prova;
  const completo = recuperacao ? codigo.length === 9 : codigo.length === 6;
  return (
    <div className="auth">
      <div className="auth-card">
        <div className="auth-logo">
          <img className="logo logo-claro" src="/logo.svg" alt="nitrous" />
          <img className="logo logo-escuro" src="/logo-escuro.svg" alt="" />
        </div>
        <h1>Conectar aplicativo</h1>
        {info.isPending || !me ? (
          <Spinner />
        ) : info.error ? (
          <p role="alert">
            Solicitação inválida. Volte ao aplicativo e tente conectar
            novamente.
          </p>
        ) : pedeCodigo ? (
          <form className="dfa-auth" onSubmit={(e) => (e.preventDefault(), completo && verificar())} data-testid="oauth-verificar">
            <div className="dfa-trilha">
              <span>Entrar</span>
              <span className="ln" />
              <b>Verificar</b>
              <span className="ln" />
              <span>Permitir</span>
            </div>
            <p className="dfa-sub">
              <strong>{info.data.client_name}</strong> quer acessar a <strong>{me.empresa}</strong>. Antes, confirme que é você com o código do aplicativo autenticador.
            </p>
            <CampoCodigo valor={codigo} onChange={(v) => (setCodigo(v), setErroCodigo(""))} recuperacao={recuperacao} erro={erroCodigo} desabilitado={busy} onCompleto={verificar} />
            <Button className="primary big" carregando={busy} disabled={!completo} data-testid="oauth-confirmar-codigo">Confirmar e continuar</Button>
            <button type="button" className="dfa-link" onClick={() => (setRecuperacao(!recuperacao), setCodigo(""), setErroCodigo(""))}>
              {recuperacao ? "Usar o aplicativo autenticador" : "Usar um código de recuperação"}
            </button>
            <p className="dfa-alt">Depois do código, você escolhe a loja e permite ou recusa, como hoje.</p>
          </form>
        ) : me.duas_etapas_exigida && !me.duas_etapas ? (
          <div className="dfa-auth">
            <Aviso tipo="warn">O seu grupo exige a verificação em duas etapas. Ligue a verificação no menu da sua conta e volte a conectar o aplicativo.</Aviso>
          </div>
        ) : (
          <>
            <p>
              <strong>{info.data.client_name}</strong> quer acessar a empresa{" "}
              {me.empresa} como {me.nome}.
            </p>
            <p>
              Este aplicativo poderá{" "}
              {pedido.scope.split(" ").includes("mcp:write")
                ? "ler e alterar"
                : "ler"}{" "}
              os dados permitidos pelo seu grupo de acesso.
            </p>
            <p>
              Depois de permitir, você volta para{" "}
              <strong data-testid="oauth-destino">{destino}</strong>. Só
              continue se reconhecer esse endereço.
            </p>
            <Field label="Loja">
              <select
                value={loja || me.loja_atual.id}
                onChange={(e) => setLoja(e.target.value)}
              >
                {me.lojas.map((l) => (
                  <option key={l.id} value={l.id}>
                    {l.nome}
                  </option>
                ))}
              </select>
            </Field>
            {erro && <p role="alert">{erro}</p>}
            <div className="actions">
              <button
                className="btn"
                disabled={busy}
                onClick={() => consentir(false)}
              >
                Recusar
              </button>
              <button
                className="btn primary"
                disabled={busy}
                onClick={() => consentir(true)}
              >
                Permitir
              </button>
            </div>
          </>
        )}
      </div>
    </div>
  );
}
