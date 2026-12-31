import { ponteiroFino, reduzMovimento } from "../lib/midia";
import { ehStatus, msgErro } from "../lib/erro";
import { useAgora } from "../lib/agora";
import { digits } from "../lib/format";
import { CheckCircle, EnvelopeSimple, Timer } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { useEffect, useRef, useState, type FormEvent } from "react";
import { abrirRetornoOAuth, haRetornoOAuth, consumirRetornoOAuth } from "../lib/retorno-oauth";
import { api, estadoEmailQuery, session } from "../lib/session";
import { avisarSeAparelhoSujo } from "../lib/offline/saida";
import { Button, Field, Input, Modal, useToast } from "../ui/ui";
import { SenhaInput } from "../ui/SenhaInput";
import { ErroOpcoes } from "../ui/ErroCarregar";
import { AuthLayout } from "./Auth";
import "./confirmar-email.css";

const intervalo = (data: string, agora: number) => Math.max(0, Math.ceil((Date.parse(data) - agora) / 1000));
const relogio = (s: number) => `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
const mensagem = (e: unknown) => msgErro(e, "Não foi possível continuar. Tente novamente.");

export function ConfirmarEmail() {
  const [token] = useState(() => new URLSearchParams(window.location.search).get("token"));
  return token ? <AcaoPorLink token={token} /> : <ConfirmarPorCodigo />;
}

export function CancelarTrocaEmail() {
  const [token] = useState(() => new URLSearchParams(window.location.search).get("token"));
  return token ? <AcaoPorLink token={token} cancelar /> : (
    <AuthLayout title="Link de cancelamento indisponível" sub="Abra o link no aviso enviado ao seu e-mail.">
      <Link className="btn primary big" to="/login">Entrar</Link>
    </AuthLayout>
  );
}

function AcaoPorLink({ token, cancelar = false }: { token: string; cancelar?: boolean }) {
  const toast = useToast();
  const [erro, setErro] = useState("");
  const [enviando, setEnviando] = useState(false);
  const [feito, setFeito] = useState(false);
  useEffect(() => {
    const url = new URL(window.location.href);
    url.searchParams.delete("token");
    window.history.replaceState(window.history.state, "", url);
  }, []);
  const confirmar = async (e: FormEvent) => {
    e.preventDefault();
    setEnviando(true);
    setErro("");
    try {
      if (cancelar) {
        await api.call(api.client.POST("/auth/email/cancelar", { body: { token } }));
      } else {
        await api.call(api.client.POST("/auth/email/link", { body: { token } }));
        if (session.confirmacao) avisarSeAparelhoSujo(await session.logout(), toast); // ROB-103
      }
      setFeito(true);
    } catch (e) {
      setErro(mensagem(e));
    } finally {
      setEnviando(false);
    }
  };
  const titulo = cancelar ? "Cancelar alteração de e-mail" : "Confirme seu e-mail";
  const sucesso = cancelar ? "Alteração de e-mail cancelada" : "E-mail confirmado";
  const descricao = cancelar
    ? (feito ? "Seu e-mail de acesso não foi alterado." : "Clique no botão para cancelar a alteração e invalidar o código do novo endereço.")
    : (feito ? "Você já pode entrar com o endereço confirmado." : "Clique no botão para confirmar seu endereço de e-mail.");
  return (
    <AuthLayout title={feito ? sucesso : titulo} sub={descricao}>
      {feito ? <Link className="btn primary big" to="/login">Entrar</Link> : (
        <form className="auth-form" onSubmit={confirmar}>
          {erro && <p className="alert" role="alert">{erro}</p>}
          <Button className="primary big" carregando={enviando} disabled={enviando}>{enviando ? "Aguarde…" : cancelar ? "Cancelar alteração" : "Confirmar e-mail"}</Button>
        </form>
      )}
    </AuthLayout>
  );
}

function CartaoCodigo({ title, sub, fechar, children }: {
  title: string; sub: React.ReactNode; fechar?: () => void; children: React.ReactNode;
}) {
  return fechar ? (
    <Modal open title={title} onClose={fechar}>
      <p className="muted">{sub}</p>
      {children}
    </Modal>
  ) : <AuthLayout title={title} sub={sub}>{children}</AuthLayout>;
}

export function ConfirmarPorCodigo({ fechar }: { fechar?: () => void }) {
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const entrada = session.confirmacao;
  const [pronto, setPronto] = useState(Boolean(entrada || session.token));
  useEffect(() => {
    if (!pronto) void session.restore().then(() => setPronto(true), () => setPronto(true));
  }, [pronto]);
  const consulta = useQuery({ ...estadoEmailQuery, enabled: pronto && Boolean(entrada || session.token) });
  const estado = consulta.data === undefined ? entrada?.estado : consulta.data;
  const [codigo, setCodigo] = useState("");
  const [confirmado, setConfirmado] = useState("");
  const [confirmadoOk, setConfirmadoOk] = useState(false);
  const atrasoRef = useRef<number>(0);
  useEffect(() => () => clearTimeout(atrasoRef.current), []);
  const [erro, setErro] = useState("");
  const [info, setInfo] = useState("");
  const [ocupado, setOcupado] = useState(false);
  const emVoo = useRef(false);
  const [trocando, setTrocando] = useState(false);
  const inputCodigo = useRef<HTMLInputElement>(null);
  const [email, setEmail] = useState("");
  const [senhaAtual, setSenhaAtual] = useState("");
  const [foco, setFoco] = useState(false);
  const agora = useAgora();
  const expira = estado ? intervalo(estado.expira_em, agora) : 0;
  useEffect(() => {
    if (expira > 0 && ponteiroFino()) inputCodigo.current?.focus();
    // eslint-disable-next-line react-hooks/exhaustive-deps -- foca só ao mudar o prazo ou a troca de e-mail; `expira` muda a cada segundo e roubaria o foco
  }, [estado?.expira_em, trocando]);
  const reenvio = estado ? intervalo(estado.reenvio_em, agora) : 0;

  const sair = async () => {
    avisarSeAparelhoSujo(await session.logout(), toast); // ROB-103: a saída continua; a pessoa sabe se ficou dado no aparelho
    qc.clear();
    await nav({ to: "/login" });
  };
  const confirmar = async (valor: string) => {
    if (valor.length !== 6 || emVoo.current || !expira) return;
    emVoo.current = true;
    setOcupado(true);
    setErro("");
    try {
      const t = await api.call(api.client.POST("/auth/email/confirmar", { body: { codigo: valor } }));
      if (t.access_token) {
        await session.aceitarConfirmacao(t);
        qc.clear();
        const retorno = consumirRetornoOAuth();
        if (retorno) {
          await abrirRetornoOAuth(retorno); // ROB-141: o código segue travado enquanto a autorização carrega
          return;
        }
      } else {
        qc.setQueryData(estadoEmailQuery.queryKey, null);
        void qc.invalidateQueries({ queryKey: ["me"] });
        void qc.invalidateQueries({ queryKey: ["funcionarios"] });
        if (estado?.troca) {
          setConfirmado(estado.email);
          return;
        }
      }
      if (entrada?.cadastro) {
        // código certo: mostra o ✓ por um instante e segue direto para a configuração («Olá»), sem passar pelo Painel
        setConfirmadoOk(true);
        await new Promise((ok) => { atrasoRef.current = window.setTimeout(ok, reduzMovimento() ? 400 : 900); });
        await nav({ to: "/configurar", replace: true });
        return;
      }
      await nav({ to: "/", replace: true });
    } catch (e) {
      setErro(mensagem(e));
      setCodigo("");
      if (ehStatus(e, 409)) void consulta.refetch();
    } finally {
      emVoo.current = false;
      setOcupado(false);
    }
  };
  const enviar = async (novo?: string) => {
    setOcupado(true);
    setErro("");
    setInfo("");
    try {
      const st = await api.call(novo
        ? api.client.POST("/auth/email/trocar", { body: { email: novo, senha_atual: senhaAtual } })
        : api.client.POST("/auth/email/reenviar"));
      if (st) {
        session.atualizarConfirmacao(st);
        qc.setQueryData(estadoEmailQuery.queryKey, st);
      }
      setCodigo("");
      setTrocando(false);
      setSenhaAtual("");
      setInfo("Um novo código foi enviado. Use o e-mail mais recente.");
    } catch (e) {
      setErro(mensagem(e));
      void consulta.refetch();
    } finally {
      setOcupado(false);
    }
  };

  const continuar = () => {
    if (fechar) fechar();
    else void nav({ to: "/" });
  };
  if (confirmadoOk) return (
    <CartaoCodigo fechar={fechar} title="E-mail confirmado" sub="Preparando o Nitrous…">
      <div className="auth-form">
        <p role="status" className="confirmacao-nota confirmada" data-testid="email-confirmado"><CheckCircle weight="fill" /> Confirmado</p>
      </div>
    </CartaoCodigo>
  );
  if (confirmado) return (
    <CartaoCodigo fechar={fechar} title="Novo e-mail confirmado" sub={<>A partir de agora, entre com <b>{confirmado}</b>. A senha não foi alterada.</>}>
      <div className="auth-form">
        <p role="status" className="confirmacao-nota confirmada">Confirmado</p>
        <button className="btn primary big" onClick={continuar}>Continuar</button>
      </div>
    </CartaoCodigo>
  );
  if (!estado) return (
    <CartaoCodigo fechar={fechar} title="Confirme seu e-mail" sub={!pronto || consulta.isFetching ? "Consultando confirmação…" : consulta.isError && !ehStatus(consulta.error, 403) ? "Confirme seu e-mail para liberar o acesso ao sistema." : "Nenhum e-mail aguarda confirmação nesta sessão."}>
      {/* a consulta falhou: não diz que «nenhum e-mail aguarda»; a faixa é a única mensagem da falha, com tentar de novo sem sair da tela, e o
          «Continuar» segue igual (TD-ERRO-LISTAS-c). No 403 a faixa não aparece e o texto volta ao de antes. */}
      {pronto && !consulta.isFetching && <ErroOpcoes q={consulta} oque="a confirmação do e-mail" />}
      {pronto && !consulta.isFetching && <button className="btn primary big" onClick={() => entrada ? void sair() : session.token ? continuar() : void nav({ to: "/login" })}>Continuar</button>}
    </CartaoCodigo>
  );

  return (
    <CartaoCodigo fechar={fechar} title={trocando ? "Alterar e-mail" : estado.troca ? "Confirme seu novo e-mail" : "Confirme seu e-mail"}
      sub={trocando ? "Informe o endereço em que deseja receber o código." : <>Um código de 6 dígitos foi enviado para <b className="confirmacao-destino">{estado.email}</b>. Digite-o abaixo para {estado.troca ? "confirmar a troca" : "liberar o acesso ao sistema"}.</>}>
      {trocando ? (
        <form className="auth-form" onSubmit={(e) => { e.preventDefault(); void enviar(email); }}>
          <Field label="E-mail novo">
            <Input kind="email" type="email" autoComplete="email" value={email} onChange={(e) => setEmail(e.target.value)} required autoFocus />
          </Field>
          <Field label="Senha atual">
            <SenhaInput autoComplete="current-password" value={senhaAtual} onChange={(e) => setSenhaAtual(e.target.value)} required />
          </Field>
          {erro && <div className="alert" role="alert">{erro}</div>}
          <button className="btn primary big" disabled={ocupado}>Enviar código para o e-mail novo</button>
          <button type="button" className="btn ghost" onClick={() => { setTrocando(false); setSenhaAtual(""); setErro(""); }}>Voltar</button>
        </form>
      ) : (
        <form className="auth-form" onSubmit={(e) => { e.preventDefault(); void confirmar(codigo); }}>
          {entrada && haRetornoOAuth() && <p className="confirmacao-nota">Depois de confirmar, você retorna à autorização do aplicativo.</p>}
          {!info && entrada && !entrada.cadastro && expira > 0 && <p className="confirmacao-nota"><EnvelopeSimple /> Sua conta ainda não foi confirmada. Use o código do e-mail mais recente.</p>}
          {info && <p role="status" className="confirmacao-nota"><EnvelopeSimple /> {info}</p>}
          {estado.troca && <p className="confirmacao-nota">Até confirmar, continue entrando com {estado.email_atual ?? "o e-mail antigo"}.</p>}
          {erro && <div className="alert" role="alert">{erro}</div>}
          {!expira && !erro && <p className="confirmacao-nota aviso"><Timer /> O código expirou. Solicite um novo código para continuar.</p>}
          <label className="confirmacao-campo">
            <span>Código de 6 dígitos</span>
            <span className="confirmacao-otp">
              <input ref={inputCodigo} aria-invalid={Boolean(erro)} value={codigo} autoComplete="one-time-code" inputMode="numeric" pattern="[0-9]*"
                disabled={!expira || ocupado} onFocus={() => setFoco(true)} onBlur={() => setFoco(false)}
                onChange={(e) => {
                  const valor = digits(e.target.value, 6);
                  setCodigo(valor);
                  setErro("");
                  if (valor.length === 6) void confirmar(valor);
                }} />
              <span aria-hidden="true" className="confirmacao-casas">
                {Array.from({ length: 6 }, (_, i) => <span className={foco && i === codigo.length ? "ativa" : ""} key={i}>{codigo[i] ?? "·"}</span>)}
              </span>
            </span>
          </label>
          <small className="muted confirmacao-ajuda">É possível colar o código completo.</small>
          {expira > 0 && <span className={`confirmacao-prazo ${expira <= 60 ? "quase" : ""}`}><Timer /> Expira em <b>{relogio(expira)}</b></span>}
          <button className="btn primary big" disabled={ocupado || codigo.length < 6 || !expira}>{ocupado ? "Aguarde…" : "Confirmar"}</button>
          <div className="confirmacao-acoes">
            <button type="button" className="btn" disabled={ocupado || reenvio > 0} onClick={() => void enviar()}>
              {reenvio ? `Reenviar em ${relogio(reenvio)}` : "Reenviar código"}
            </button>
            {!estado.troca && <button type="button" className="btn ghost" disabled={ocupado} onClick={() => { setTrocando(true); setErro(""); }}>Alterar e-mail</button>}
          </div>
          {reenvio > 60 && <p className="muted">Foram solicitados 5 códigos na última hora. O último código enviado permanece válido até expirar.</p>}
          <small className="muted confirmacao-ajuda">Não recebeu? Verifique as pastas <b>Spam</b> e <b>Promoções</b>. Cada código novo cancela o anterior.</small>
          {estado.troca
            ? <button type="button" className="btn ghost" onClick={continuar}>Fazer depois</button>
            : <div className="auth-alt">Não é você? <button type="button" className="btn ghost" onClick={() => void sair()}>Sair</button></div>}
        </form>
      )}
    </CartaoCodigo>
  );
}
