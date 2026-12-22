import { msgErroSimples, temErrosDeCampo } from "../lib/erro";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { lazy, Suspense, useEffect, useState, type FormEvent } from "react";
import { abrirRetornoOAuth, consumirRetornoOAuth } from "../lib/retorno-oauth";
import { api, consumirAvisoLogin, session } from "../lib/session";
import { Field, Input, Spinner } from "../ui/ui";
import { ErroOpcoes } from "../ui/ErroCarregar";

/**
 * «Confirme seu e-mail» fica fora do pedaço inicial (orçamento de 170 KB). O pedaço é baixado quando «Entrar» ou «Criar conta» monta
 * e de novo antes de navegar, então a tela nova aparece junto com o endereço (ROB-141), sem o atraso da carga sob demanda.
 */
export const carregarConfirmarEmail = () => import("./ConfirmarEmail");
const aguardarConfirmarEmail = () => carregarConfirmarEmail().catch(() => undefined); // melhor-esforço: sem rede o pedaço é pedido de novo pela rota
const usePreCargaConfirmarEmail = () => useEffect(() => void aguardarConfirmarEmail(), []);

// A segunda etapa da entrada (verificação em duas etapas) só carrega para quem a tem ligada ou exigida.
const VerificacaoEntrada = lazy(() => import("./VerificacaoEntrada"));
// O desafio do cadastro (EMP-01) só carrega quando o servidor informa a chave do Turnstile.
const Turnstile = lazy(() => import("../ui/Turnstile"));

export function AuthLayout({ title, sub, children }: { title: string; sub: React.ReactNode; children: React.ReactNode }) {
  return (
    <div className="auth">
      <div className="auth-card reveal">
        <div className="auth-logo">
          <img className="logo logo-claro" src="/logo.svg" alt="nitrous" />
          <img className="logo logo-escuro" src="/logo-escuro.svg" alt="" />
        </div>
        <h1>{title}</h1>
        <p className="muted">{sub}</p>
        {children}
      </div>
    </div>
  );
}

/** O servidor pode fechar o cadastro público (NITROUS_CADASTRO_ABERTO=false); a API também recusa com 403. */
function useCadastroAberto() {
  return useQuery({ queryKey: ["auth-opcoes"], queryFn: () => api.call(api.client.GET("/auth/opcoes")), staleTime: 60_000, retry: false });
}

export function Login() {
  usePreCargaConfirmarEmail();
  const nav = useNavigate();
  const qc = useQueryClient();
  const opcoes = useCadastroAberto();
  const cadastroAberto = opcoes.data?.cadastro_aberto === true;
  const [email, setEmail] = useState("");
  const [senha, setSenha] = useState("");
  const [erro, setErro] = useState(consumirAvisoLogin);
  const [enviando, setEnviando] = useState(false);
  const [verificacao, setVerificacao] = useState<Schemas["VerificacaoPendente"] | null>(null);
  const concluir = async (confirmacao?: Schemas["ConfirmacaoEmail"]) => {
    qc.clear();
    if (confirmacao) {
      await aguardarConfirmarEmail();
      await nav({ to: "/confirmar-email" });
      return;
    }
    // ROB-141: só termina quando a tela nova montou (o pedaço dela pode demorar); até lá o envio segue ocupado, sem repetir
    const retorno = consumirRetornoOAuth();
    if (retorno) await abrirRetornoOAuth(retorno); else await nav({ to: "/" });
  };
  const enviar = async (e: FormEvent) => {
    e.preventDefault();
    setErro("");
    setEnviando(true);
    try {
      const r = await session.login(email, senha);
      if (r.verificacao) {
        setSenha("");
        setVerificacao(r.verificacao);
        return;
      }
      await concluir(r.confirmacao);
    } catch (err) {
      setErro(msgErroSimples(err, "Não foi possível entrar agora. Tente de novo."));
    } finally {
      setEnviando(false);
    }
  };
  if (verificacao) {
    return (
      <Suspense fallback={<AuthLayout title="Verificação em duas etapas" sub=""><Spinner /></AuthLayout>}>
        <VerificacaoEntrada verificacao={verificacao} onConcluir={concluir} onTrocar={() => setVerificacao(null)} />
      </Suspense>
    );
  }
  return (
    <AuthLayout title="Entrar" sub="Use o e-mail e a senha da sua conta.">
      <form onSubmit={enviar} className="auth-form">
        <Field label="E-mail">
          <Input kind="email" type="email" autoComplete="email" required readOnly={enviando} value={email} onChange={(e) => setEmail(e.target.value)} autoFocus placeholder="voce@empresa.com.br" />
        </Field>
        <Field label="Senha">
          <Input type="password" autoComplete="current-password" required readOnly={enviando} value={senha} onChange={(e) => setSenha(e.target.value)} />
        </Field>
        <Link className="auth-forgot" to="/esqueci-senha">
          Esqueci a senha
        </Link>
        {erro && (
          <div className="alert" role="alert">
            {erro}
          </div>
        )}
        <button className="btn primary big" disabled={enviando}>
          {enviando ? "Entrando…" : "Entrar"}
        </button>
      </form>
      {cadastroAberto ? (
        <p className="auth-alt">
          Ainda não tem conta? <Link to="/cadastro">Cadastre sua empresa</Link>
        </p>
      ) : (
        // as opções não carregaram: avisa com «Tentar de novo» sem tirar a pessoa da entrada; o formulário segue igual (TD-ERRO-LISTAS-c)
        <ErroOpcoes q={opcoes} oque="as opções de cadastro" />
      )}
    </AuthLayout>
  );
}

export function CadastroEmpresa() {
  usePreCargaConfirmarEmail();
  const cadastroAberto = useCadastroAberto();
  const nav = useNavigate();
  const qc = useQueryClient();
  const [f, setF] = useState({ empresa: "", nome: "", email: "", senha: "" });
  const [erros, setErros] = useState<Record<string, string>>({});
  const [erro, setErro] = useState("");
  const [enviando, setEnviando] = useState(false);
  const chaveTurnstile = cadastroAberto.data?.turnstile_site_key ?? "";
  const [desafio, setDesafio] = useState("");
  const [novoDesafio, setNovoDesafio] = useState(0);
  const set = (k: keyof typeof f) => (e: React.ChangeEvent<HTMLInputElement>) => setF({ ...f, [k]: e.target.value });
  const enviar = async (e: FormEvent) => {
    e.preventDefault();
    setErro("");
    setErros({});
    setEnviando(true);
    try {
      const confirmacao = await session.cadastrar(chaveTurnstile ? { ...f, turnstile_token: desafio } : f);
      qc.clear();
      if (confirmacao) {
        await aguardarConfirmarEmail();
        await nav({ to: "/confirmar-email" });
        return;
      }
      const retorno = consumirRetornoOAuth();
      // empresa nova: o dono começa pela configuração («Configurar o Nitrous», ONB-01); a autorização OAuth em curso tem prioridade
      if (retorno) await abrirRetornoOAuth(retorno); else await nav({ to: "/configurar" });
    } catch (err) {
      if (chaveTurnstile) {
        setDesafio(""); // o token vale uma vez só: o botão espera o desafio novo
        setNovoDesafio((n) => n + 1);
      }
      if (err instanceof ApiError) {
        setErros(err.fields);
        if (!temErrosDeCampo(err)) setErro(err.message);
        // o servidor pediu o desafio que a tela não tinha (opções não carregaram ou ele foi ligado agora): busca a chave
        if (!chaveTurnstile && err.fields.turnstile_token) void cadastroAberto.refetch();
      } else setErro("Não foi possível concluir agora. Tente de novo.");
    } finally {
      setEnviando(false);
    }
  };
  if (cadastroAberto.data?.cadastro_aberto === false) {
    return (
      <AuthLayout title="Cadastro fechado" sub="Este servidor não aceita empresas novas. Peça acesso a quem administra o sistema.">
        <p className="auth-alt" data-testid="cadastro-fechado">
          Já tem conta? <Link to="/login">Entrar</Link>
        </p>
      </AuthLayout>
    );
  }
  return (
    <AuthLayout title="Cadastre sua empresa" sub="Em um minuto você começa a usar. Depois dá para adicionar lojas e equipe.">
      <ErroOpcoes q={cadastroAberto} oque="as opções de cadastro" />
      <form onSubmit={enviar} className="auth-form">
        <Field label="Nome da empresa" error={erros.empresa}>
          <Input required readOnly={enviando} value={f.empresa} onChange={set("empresa")} autoFocus placeholder="Loja Centro" />
        </Field>
        <Field label="Seu nome" error={erros.nome}>
          <Input required readOnly={enviando} value={f.nome} onChange={set("nome")} autoComplete="name" />
        </Field>
        <Field label="E-mail" error={erros.email}>
          <Input kind="email" type="email" required readOnly={enviando} value={f.email} onChange={set("email")} autoComplete="email" />
        </Field>
        <Field label="Senha" error={erros.senha} hint="Pelo menos 8 caracteres.">
          <Input type="password" required readOnly={enviando} value={f.senha} onChange={set("senha")} autoComplete="new-password" />
        </Field>
        {chaveTurnstile && (
          <div className={`f ${erros.turnstile_token ? "has-error" : ""}`}>
            <span>Verificação de segurança</span>
            <Suspense fallback={<Spinner />}>
              <Turnstile siteKey={chaveTurnstile} onToken={setDesafio} reiniciar={novoDesafio} />
            </Suspense>
            {erros.turnstile_token && <small className="err">{erros.turnstile_token}</small>}
          </div>
        )}
        {erro && (
          <div className="alert" role="alert">
            {erro}
          </div>
        )}
        <button className="btn primary big" disabled={enviando || (!!chaveTurnstile && !desafio)}>
          {enviando ? "Criando…" : "Criar conta"}
        </button>
      </form>
      <p className="auth-alt">
        Já tem conta? <Link to="/login">Entrar</Link>
      </p>
    </AuthLayout>
  );
}
