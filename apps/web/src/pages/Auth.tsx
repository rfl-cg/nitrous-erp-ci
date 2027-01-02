import { msgErroSimples, temErrosDeCampo } from "../lib/erro";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { lazy, Suspense, useEffect, useState, type FormEvent } from "react";
import { abrirRetornoOAuth, consumirRetornoOAuth } from "../lib/retorno-oauth";
import { api, consumirAvisoLogin, session, sinalDeTempo } from "../lib/session";
import { Button, Field, Input, Spinner, useToast } from "../ui/ui";
import { SenhaInput } from "../ui/SenhaInput";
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

// SAAS-04: as etapas com plano só carregam quando o servidor liga a escolha de plano.
const CadastroComPlano = lazy(() => import("./cadastro/CadastroComPlano"));
// O cupom do link de divulgação vem no fragmento (`/cadastro#cupom=…`): não vai ao servidor nem aos registros, e sai do endereço.
let cupomDoLink = "";
function lerCupomDoLink() {
  const achado = /^#cupom=(.*)$/.exec(location.hash);
  if (!achado) return cupomDoLink;
  history.replaceState(history.state, "", location.pathname + location.search);
  try {
    cupomDoLink = decodeURIComponent(achado[1]);
  } catch {
    // melhor-esforço: fragmento mal formado: segue sem cupom
  }
  return cupomDoLink;
}

// As três barras do símbolo (design/marca/nitrous-icone-flat.svg); o resto do desenho vai direto no SVG.
const BARRAS = [
  "M528 805Q528 785 548 781L635 761Q655 757 655 777L655 886Q655 906 636 910L547 931Q528 935 528 915Z",
  "M703 692Q703 672 723 668L808 649Q828 645 828 665L828 842Q828 862 809 867L722 888Q703 893 703 873Z",
  "M876 583Q876 563 895 557L981 529Q1000 523 1000 543L1000 792Q1000 812 981 818L895 846Q876 852 876 832Z",
];
let barrasSubiram = false; // sobem só na primeira tela de entrada; passar de uma para outra não repete

/** Casca de toda tela de entrada («Noite», sempre escura): a marca gigante ao fundo e o formulário com a logo. */
export function AuthLayout({ title, sub, children }: { title: string; sub?: React.ReactNode; children: React.ReactNode }) {
  const [subir] = useState(() => !barrasSubiram);
  useEffect(() => {
    barrasSubiram = true;
    // a barra do navegador no celular acompanha o fundo; ao sair, volta a cor de antes
    const meta = document.querySelector<HTMLMetaElement>('meta[name="theme-color"]');
    if (!meta) return;
    const antes = meta.content;
    meta.content = getComputedStyle(document.documentElement).getPropertyValue("--bg").trim();
    return () => void (meta.content = antes);
  }, []);
  return (
    <div className="auth">
      <div className="auth-marca" aria-hidden="true">
        <svg className={subir ? "sobe" : undefined} viewBox="150 90 990 1010" focusable="false">
          <path className="m1" d="M175 456Q175 361 265 330L841 128Q912 103 912 178L912 292Q912 300 905 303L373 502Q352 510 352 532L352 884Q352 890 346 891L258 909Q175 925 175 840Z" />
          <path className="m2" d="M380 640Q380 545 470 514L1030 316Q1120 285 1120 380L1120 861Q1120 946 1037 963L463 1077Q380 1094 380 1009Z" />
          {BARRAS.map((d) => <path key={d} className="barra" d={d} />)}
        </svg>
      </div>
      <div className="auth-card reveal">
        <div className="auth-logo">
          {/* com cores forçadas num esquema claro o fundo vira branco: sai a logo de letras escuras */}
          <picture>
            <source media="(forced-colors: active) and (prefers-color-scheme: light)" srcSet="/logo.svg" />
            <img className="logo" src="/logo-escuro.svg" alt="nitrous" />
          </picture>
        </div>
        <h1>{title}</h1>
        {sub && <p className="muted auth-sub">{sub}</p>}
        {children}
      </div>
    </div>
  );
}

const PRAZO_DAS_OPCOES = 10_000;

/** O servidor pode fechar o cadastro público (NITROUS_CADASTRO_ABERTO=false); a API também recusa com 403. */
function useCadastroAberto() {
  // com prazo: sem resposta, a tela de cadastro mostra o formulário comum em vez de ficar só no indicador de carregamento
  return useQuery({ queryKey: ["auth-opcoes"], queryFn: () => api.call(api.client.GET("/auth/opcoes", { signal: sinalDeTempo(PRAZO_DAS_OPCOES) })), staleTime: 60_000, retry: false });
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
      setErro(msgErroSimples(err, "Não foi possível entrar agora. Tente novamente."));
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
    <AuthLayout title="Entre na sua empresa">
      <form onSubmit={enviar} className="auth-form">
        <Field label="E-mail">
          <Input kind="email" type="email" autoComplete="email" required readOnly={enviando} value={email} onChange={(e) => setEmail(e.target.value)} autoFocus placeholder="voce@empresa.com.br" />
        </Field>
        <div className="auth-senha">
          <Field label="Senha">
            <SenhaInput autoComplete="current-password" required readOnly={enviando} value={senha} onChange={(e) => setSenha(e.target.value)} />
          </Field>
          <Link className="auth-forgot" to="/esqueci-senha">
            Esqueci a senha
          </Link>
        </div>
        {erro && (
          <div className="alert" role="alert">
            {erro}
          </div>
        )}
        <Button className="primary big" carregando={enviando} disabled={enviando}>
          {enviando ? "Entrando…" : "Entrar"}
        </Button>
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
  const toast = useToast();
  const [f, setF] = useState({ empresa: "", nome: "", email: "", senha: "" });
  const [erros, setErros] = useState<Record<string, string>>({});
  const [erro, setErro] = useState("");
  const [enviando, setEnviando] = useState(false);
  const chaveTurnstile = cadastroAberto.data?.turnstile_site_key ?? "";
  const [desafio, setDesafio] = useState("");
  const [novoDesafio, setNovoDesafio] = useState(0);
  const [cupom] = useState(lerCupomDoLink);
  // o dono desligou a escolha de plano com a tela aberta
  const [semEscolha, setSemEscolha] = useState(false);
  const set = (k: keyof typeof f) => (e: React.ChangeEvent<HTMLInputElement>) => setF({ ...f, [k]: e.target.value });
  const enviar = async (e: FormEvent) => {
    e.preventDefault();
    setErro("");
    setErros({});
    setEnviando(true);
    try {
      // sem as opções não se sabe se há seleção de plano: relê antes de criar a conta, para não criá-la sem plano e sem cupom
      if (!cadastroAberto.data) {
        const { data } = await cadastroAberto.refetch();
        if (!data) return setErro("A conta não foi criada: as opções de cadastro não foram carregadas. Tente novamente.");
        if (data.escolha_de_plano) return void toast("A conta ainda não foi criada. Selecione o plano para concluir o cadastro.");
        // cadastro fechado ou verificação de segurança: a tela passa a mostrar
        if (!data.cadastro_aberto || data.turnstile_site_key) return;
      }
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
      } else setErro("Não foi possível concluir agora. Tente novamente.");
    } finally {
      setEnviando(false);
    }
  };
  if (cadastroAberto.data?.cadastro_aberto === false) {
    return (
      <AuthLayout title="Cadastro fechado" sub="Este servidor não aceita empresas novas. Solicite acesso ao administrador do sistema.">
        <p className="auth-alt" data-testid="cadastro-fechado">
          Já tem conta? <Link to="/login">Entrar</Link>
        </p>
      </AuthLayout>
    );
  }
  // sem a resposta das opções não se sabe qual cadastro mostrar: espera, para não trocar de formulário diante da pessoa
  if (cadastroAberto.isLoading && !cadastroAberto.isFetched) {
    return (
      <AuthLayout title="Cadastre sua empresa">
        <Spinner />
      </AuthLayout>
    );
  }
  if (cadastroAberto.data?.escolha_de_plano && !semEscolha) {
    return (
      <Suspense fallback={<AuthLayout title="Cadastre sua empresa"><Spinner /></AuthLayout>}>
        <CadastroComPlano
          inicial={f}
          cupomDoLink={cupom}
          chaveTurnstile={chaveTurnstile}
          aoDesligar={(digitado) => {
            setF(digitado);
            setSemEscolha(true);
            void cadastroAberto.refetch();
          }}
        />
      </Suspense>
    );
  }
  return (
    <AuthLayout title="Cadastre sua empresa" sub="O cadastro leva cerca de um minuto. Depois, é possível adicionar lojas e equipe.">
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
          <SenhaInput required readOnly={enviando} value={f.senha} onChange={set("senha")} autoComplete="new-password" />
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
        <Button className="primary big" carregando={enviando} disabled={enviando || (!!chaveTurnstile && !desafio)}>
          {enviando ? "Criando…" : "Criar conta"}
        </Button>
      </form>
      <p className="auth-alt">
        Já tem conta? <Link to="/login">Entrar</Link>
      </p>
    </AuthLayout>
  );
}
