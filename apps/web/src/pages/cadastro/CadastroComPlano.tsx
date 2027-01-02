// SAAS-04: cadastro em etapas (Acesso, Empresa, Plano) quando o dono liga a escolha de plano. Um único envio no fim; o servidor
// confere tudo e registra o pedido. Não é cobrança.
import { ApiError, type Schemas } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { lazy, Suspense, useEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import { ehNaoEncontrado, msgErroSimples, temErrosDeCampo } from "../../lib/erro";
import { paraCentavos } from "../../lib/numeros";
import { brl, contagem, maskCNPJ, validarCNPJ } from "../../lib/format";
import { abrirRetornoOAuth, consumirRetornoOAuth } from "../../lib/retorno-oauth";
import { api, session } from "../../lib/session";
import { ErroCarregar } from "../../ui/ErroCarregar";
import { SenhaInput } from "../../ui/SenhaInput";
import { Button, Field, Input, Spinner, useToast } from "../../ui/ui";
import { useAcaoUnica } from "../../ui/useAcaoUnica";
import { VoltaDaEtapa } from "../../ui/VoltaDaEtapa";
import { AuthLayout, carregarConfirmarEmail } from "../Auth";
import { apagarRascunho, guardarRascunho, lerRascunho, type Rascunho } from "./rascunho";
import { comDependencias, resumir, type Catalogo, type Ciclo } from "./resumo";
import "./cadastro.css";

const Turnstile = lazy(() => import("../../ui/Turnstile"));

const ETAPAS = ["Acesso", "Empresa", "Plano", "Conclusão"];
const ETAPA_DO_CAMPO: Record<string, number> = { nome: 0, email: 0, senha: 0, empresa: 1, cnpj: 1 };
const INDEFINIDO = "Preço não definido";
const PRAZO_DO_AVISO = 30_000;
const dinheiro = (centavos: number) => brl(centavos / 100);
const precoDe = (v: string | undefined, periodo: string) => (v === undefined ? INDEFINIDO : `${brl(v)} ${periodo}`);

type Inicial = { empresa: string; nome: string; email: string; senha: string };
/** A prévia do cupom (`POST /auth/cupom`). */
type Beneficio = Schemas["BeneficioCupom"];

function conferirCupom(body: { codigo: string; plano: string; ciclo: Ciclo; cnpj: string }): Promise<Beneficio> {
  return api.call(api.client.POST("/auth/cupom", { body }));
}

type Props = { inicial: Inicial; cupomDoLink: string; chaveTurnstile: string; /** A escolha de plano deixou de existir: volta ao cadastro comum com o que foi digitado. */ aoDesligar: (digitado: Inicial) => void };

export default function CadastroComPlano({ inicial, cupomDoLink, chaveTurnstile, aoDesligar }: Props) {
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const [salvo] = useState(lerRascunho);
  const [r, setR] = useState<Rascunho>(() => ({
    ...salvo,
    passo: 0,
    nome: inicial.nome || salvo.nome,
    email: inicial.email || salvo.email,
    empresa: inicial.empresa || salvo.empresa,
    cupom: cupomDoLink || salvo.cupom,
  }));
  // a etapa em que a pessoa estava antes de recarregar: volta para ela depois de informar a senha
  const [retomar, setRetomar] = useState(salvo.passo);
  const [senha, setSenha] = useState(inicial.senha);
  const [erros, setErros] = useState<Record<string, string>>({});
  const [erro, setErro] = useState("");
  const [desafio, setDesafio] = useState("");
  const [novoDesafio, setNovoDesafio] = useState(0);
  const [cupomVisto, setCupomVisto] = useState<{ de: string; ok: boolean; texto: string; tipo?: string } | null>(null);
  const formulario = useRef<HTMLFormElement>(null);
  const titulo = useRef<HTMLHeadingElement>(null);
  const passo = r.passo;
  const mudar = (parte: Partial<Rascunho>) => setR((atual) => ({ ...atual, ...parte }));
  const irPara = (destino: number) => {
    setErro("");
    mudar({ passo: destino });
  };

  // sair do cadastro apaga o rascunho (computador compartilhado); recarregar a página não desmonta a tela e o mantém
  useEffect(() => apagarRascunho, []);
  useEffect(() => guardarRascunho({ ...r, passo: Math.max(r.passo, retomar) }), [r, retomar]);
  const anterior = useRef(passo);
  useEffect(() => {
    if (anterior.current === passo) return;
    anterior.current = passo;
    titulo.current?.focus();
  }, [passo]);

  const catalogo = useQuery({ queryKey: ["auth-planos"], queryFn: () => api.call(api.client.GET("/auth/planos")) as Promise<Catalogo>, staleTime: 60_000, retry: false });
  const c = catalogo.data;
  const desligada = ehNaoEncontrado(catalogo.error);
  useEffect(() => {
    if (desligada) aoDesligar({ empresa: r.empresa, nome: r.nome, email: r.email, senha });
    // eslint-disable-next-line react-hooks/exhaustive-deps -- dispara uma vez, quando a escolha deixa de existir; digitar depois não repete
  }, [desligada]);
  const planos = c?.planos ?? [];
  // null: ainda não escolheu (vale o indicado). Um plano que sumiu não é trocado por outro sem a pessoa escolher.
  const plano = r.plano === null ? (planos.find((p) => p.destaque)?.codigo ?? "") : planos.some((p) => p.codigo === r.plano) ? r.plano : "";
  const resumo = c ? resumir(c, plano, r.ciclo, r.servicos) : null;
  const marcados = c ? comDependencias(c, r.servicos) : new Set<string>();
  const alvoDoCupom = `${r.cupom.trim()}|${plano}|${r.ciclo}|${r.cnpj}`;
  const cupomConferido = cupomVisto?.de === alvoDoCupom ? cupomVisto : null;
  const erroDoCupom = erros.cupom ?? (cupomConferido && !cupomConferido.ok ? cupomConferido.texto : undefined);
  const testeAmpliado = cupomConferido?.ok && cupomConferido.tipo === "teste_ampliado";
  // o erro de plano, serviço ou cupom fica longe do botão: leva o foco e a rolagem até o campo
  useEffect(() => {
    if (!(erros.plano || erros.servicos || erroDoCupom)) return;
    const alvo = formulario.current?.querySelector<HTMLElement>("[data-erro-do-campo]");
    const foco = alvo?.querySelector<HTMLElement>("input:not(:disabled)") ?? alvo;
    foco?.focus({ preventScroll: true });
    alvo?.scrollIntoView({ block: "center" });
    // eslint-disable-next-line react-hooks/exhaustive-deps -- erroDoCupom sai de cupomVisto
  }, [erros, cupomVisto]); // só quando chega um erro novo: trocar de plano não pode tirar o foco de quem seleciona

  // sem erro, devolve o mesmo objeto: um objeto novo levaria o foco de volta a outro campo com erro
  const limparErroDoCupom = () => setErros((atual) => (atual.cupom ? Object.fromEntries(Object.entries(atual).filter(([campo]) => campo !== "cupom")) : atual));

  const aplicar = useAcaoUnica(async () => {
    const codigo = r.cupom.trim();
    if (!codigo) return;
    if (!plano) return setErros({ plano: "Selecione um plano." });
    const de = alvoDoCupom;
    limparErroDoCupom();
    try {
      const b = await conferirCupom({ codigo, plano, ciclo: r.ciclo, cnpj: r.cnpj });
      setCupomVisto({ de, ok: true, tipo: b.tipo, texto: b.vale_na_cobranca ? `${b.descricao}. Vale quando a cobrança começar.` : b.descricao });
    } catch (e) {
      let texto = e instanceof ApiError ? (e.fields.cupom ?? e.fields.cnpj) : undefined;
      if (ehNaoEncontrado(e)) texto = "Cupom inválido ou indisponível.";
      setCupomVisto({ de, ok: false, texto: texto ?? msgErroSimples(e, "Não foi possível conferir o cupom. Tente novamente.") });
    }
  });

  const criar = useAcaoUnica(async () => {
    setErro("");
    setErros({});
    const servicos = resumo?.extras.map((s) => s.codigo) ?? [];
    const corpo: Schemas["CadastroInput"] = { empresa: r.empresa, nome: r.nome, email: r.email, senha, cnpj: r.cnpj || undefined, turnstile_token: chaveTurnstile ? desafio : undefined };
    if (resumo) Object.assign(corpo, { plano, ciclo: r.ciclo, servicos, cupom: r.cupom.trim() || undefined });
    try {
      let gravado: Schemas["Tokens"]["assinatura"];
      const confirmacao = await session.cadastrar(corpo, r.chave, (t) => (gravado = t.assinatura));
      apagarRascunho();
      qc.clear();
      const centavos = (v?: string) => (v === undefined ? null : paraCentavos(Number(v)));
      // aviso longo e com troca de tela: fica até ser fechado, por até meio minuto
      const avisar = (msg: string) => toast(msg, "ok", { rotulo: "Fechar", duracaoMs: PRAZO_DO_AVISO, aoTocar: () => undefined });
      // o dono desativou a seleção de plano entre a tela e o envio: o servidor cria a conta e ignora a escolha
      if (resumo && !gravado)
        avisar(`A seleção de plano foi desativada durante o cadastro. A conta foi criada sem o plano selecionado${r.cupom.trim() ? " e sem o cupom" : ""}.`);
      if (resumo && gravado && (centavos(gravado.valor_plano) !== resumo.valorPlano || centavos(gravado.valor_servicos) !== resumo.valorServicos))
        avisar(
          `Os preços mudaram durante o cadastro. Valor registrado do plano: ${precoDe(gravado.valor_plano, gravado.ciclo === "anual" ? "por ano" : "por mês")}.` +
            (gravado.servicos?.length ? ` Valor registrado dos serviços: ${precoDe(gravado.valor_servicos, "por mês")}.` : ""),
        );
      if (confirmacao) {
        await carregarConfirmarEmail().catch(() => undefined); // melhor-esforço: sem rede o pedaço é pedido de novo pela rota
        await nav({ to: "/confirmar-email" });
        return;
      }
      const retorno = consumirRetornoOAuth();
      if (retorno) await abrirRetornoOAuth(retorno); else await nav({ to: "/configurar" });
    } catch (err) {
      if (chaveTurnstile) {
        setDesafio(""); // o token vale uma vez só
        setNovoDesafio((n) => n + 1);
      }
      if (!(err instanceof ApiError)) return setErro("Não foi possível concluir agora. Tente novamente.");
      setErros(err.fields);
      if (!temErrosDeCampo(err)) return setErro(err.message);
      if (err.fields.plano) {
        mudar({ plano: "" });
        void catalogo.refetch();
      }
      if (err.fields.servicos) void catalogo.refetch();
      const etapa = Math.min(...Object.keys(err.fields).map((k) => ETAPA_DO_CAMPO[k] ?? 2));
      mudar({ passo: etapa });
    }
  });

  const avancar = (e: FormEvent) => {
    e.preventDefault();
    setErros({});
    if (passo === 0) {
      const destino = retomar > 0 && r.empresa.trim() ? retomar : 1;
      setRetomar(0);
      return irPara(destino);
    }
    if (passo === 1) {
      if (r.cnpj && !validarCNPJ(r.cnpj)) return setErros({ cnpj: "CNPJ inválido." });
      return irPara(2);
    }
    // o recarregamento pode ter levado a senha (nunca guardada)
    if (!senha) return irPara(0);
    if (planos.length > 0 && !resumo) return setErros({ plano: "Selecione um plano." });
    void criar.executar();
  };

  const periodo = r.ciclo === "anual" ? "por ano" : "por mês";
  const botoes = (principal: ReactNode) => (
    <>
      {principal}
      {passo > 0 && (
        <Button type="button" className="cad-voltar" onClick={() => irPara(passo - 1)} disabled={criar.ocupado}>
          Voltar
        </Button>
      )}
    </>
  );

  return (
    <AuthLayout title="Cadastre sua empresa">
      <ol className="cad-etapas" aria-label="Etapas do cadastro">
        {ETAPAS.map((nome, i) => (
          <li key={nome} aria-current={i === passo ? "step" : undefined} data-feita={i < passo || undefined}>
            {nome}
          </li>
        ))}
      </ol>
      {Array.from({ length: passo }, (_, i) => (
        <VoltaDaEtapa key={i} aoVoltar={() => irPara(i)} />
      ))}
      <form onSubmit={avancar} className="auth-form" ref={formulario}>
        <h2 className="cad-titulo" ref={titulo} tabIndex={-1}>
          {["Dados de acesso", "Dados da empresa", "Seleção do plano"][passo]}
        </h2>
        {passo === 0 && (
          <>
            {retomar > 0 && !senha && <p className="cad-nota" role="status">Informe a senha novamente para continuar o cadastro.</p>}
            <Field label="Seu nome" error={erros.nome}>
              <Input required value={r.nome} onChange={(e) => mudar({ nome: e.target.value })} autoComplete="name" autoFocus />
            </Field>
            <Field label="E-mail" error={erros.email}>
              <Input kind="email" type="email" required value={r.email} onChange={(e) => mudar({ email: e.target.value })} autoComplete="email" />
            </Field>
            <Field label="Senha" error={erros.senha} hint="Pelo menos 8 caracteres.">
              <SenhaInput required minLength={8} value={senha} onChange={(e) => setSenha(e.target.value)} autoComplete="new-password" />
            </Field>
            {botoes(<Button className="primary big">Continuar</Button>)}
          </>
        )}
        {passo === 1 && (
          <>
            <Field label="Nome da empresa" error={erros.empresa}>
              <Input required minLength={2} value={r.empresa} onChange={(e) => mudar({ empresa: e.target.value })} placeholder="Loja Centro" />
            </Field>
            <Field label="CNPJ (opcional)" error={erros.cnpj}>
              <Input kind="cpfcnpj" value={r.cnpj} onChange={(e) => mudar({ cnpj: maskCNPJ(e.target.value) })} />
            </Field>
            {botoes(<Button className="primary big">Continuar</Button>)}
          </>
        )}
        {passo === 2 && (
          <>
            {catalogo.isLoading && <Spinner label="Carregando os planos" />}
            {catalogo.isError && !c && <ErroCarregar q={catalogo} oque="os planos" />}
            {c && planos.length === 0 && (
              <p className="cad-nota" role="status">
                Nenhum plano disponível no momento. A conta será criada com o período de teste.
                {r.cupom.trim() ? ` O cupom ${r.cupom.trim()} não foi aplicado.` : ""}
              </p>
            )}
            {c && planos.length > 0 && (
              <>
                <fieldset className="cad-grupo cad-ciclo">
                  <legend>Forma de cobrança</legend>
                  {(["mensal", "anual"] as const).map((ciclo) => (
                    <label key={ciclo} className="cad-opcao">
                      <input type="radio" name="ciclo" checked={r.ciclo === ciclo} onChange={() => mudar({ ciclo })} />
                      <span>{ciclo === "mensal" ? "Mensal" : "Anual"}</span>
                    </label>
                  ))}
                </fieldset>
                <fieldset className="cad-grupo" tabIndex={-1} aria-invalid={erros.plano ? true : undefined} data-erro-do-campo={erros.plano ? true : undefined}>
                  <legend>Plano</legend>
                  {planos.map((p) => (
                    <label key={p.codigo} className="cad-opcao">
                      <input type="radio" name="plano" value={p.codigo} checked={plano === p.codigo} onChange={() => mudar({ plano: p.codigo })} />
                      <span>
                        <b>{p.nome}</b>
                        <span>{precoDe(r.ciclo === "anual" ? p.preco_anual : p.preco_mensal, periodo)}</span>
                        <small>
                          {p.max_usuarios ? contagem(p.max_usuarios, "usuário", "usuários") : "Usuários sem limite"} · {p.max_lojas ? contagem(p.max_lojas, "loja", "lojas") : "Lojas sem limite"}
                          {p.max_notas_mes ? ` · ${contagem(p.max_notas_mes, "nota", "notas")} por mês` : ""}
                          {p.max_mensagens_mes ? ` · ${contagem(p.max_mensagens_mes, "mensagem", "mensagens")} por mês` : ""}
                        </small>
                        {p.descricao && <small>{p.descricao}</small>}
                        {p.destaque && <em className="cad-indicado">Indicado</em>}
                      </span>
                    </label>
                  ))}
                  {erros.plano && <small className="err" role="alert">{erros.plano}</small>}
                </fieldset>
                {(c.servicos ?? []).length > 0 && (
                  <fieldset className="cad-grupo" tabIndex={-1} data-erro-do-campo={erros.servicos ? true : undefined}>
                    <legend>Serviços adicionais</legend>
                    {(c.servicos ?? []).map((s) => {
                      const incluido = (resumo?.plano.servicos ?? []).includes(s.codigo);
                      const exigidoPor = (c.servicos ?? []).find((o) => r.servicos.includes(o.codigo) && comDependencias(c, o.depende ?? []).has(s.codigo));
                      return (
                        <label key={s.codigo} className="cad-opcao">
                          <input
                            type="checkbox"
                            checked={incluido || marcados.has(s.codigo)}
                            disabled={incluido || !!exigidoPor}
                            onChange={(e) => mudar({ servicos: e.target.checked ? [...r.servicos, s.codigo] : r.servicos.filter((x) => x !== s.codigo) })}
                          />
                          <span>
                            <b>{s.nome}</b>
                            <span>{incluido ? "Incluído no plano" : precoDe(s.preco_mensal, "por mês")}</span>
                            {exigidoPor && !incluido && <small>Necessário para {exigidoPor.nome}</small>}
                            {s.descricao && <small>{s.descricao}</small>}
                          </span>
                        </label>
                      );
                    })}
                    {erros.servicos && <small className="err" role="alert">{erros.servicos}</small>}
                  </fieldset>
                )}
                {resumo && <Resumo resumo={resumo} ciclo={r.ciclo} />}
                <div className="cad-cupom" data-erro-do-campo={erroDoCupom ? true : undefined}>
                  <Field label="Cupom (opcional)" error={erroDoCupom}>
                    <Input
                      value={r.cupom}
                      onChange={(e) => {
                        limparErroDoCupom();
                        mudar({ cupom: e.target.value.toUpperCase() });
                      }}
                      // Enter ou «Ir» aplicam o cupom; nunca criam a empresa
                      onKeyDown={(e) => {
                        if (e.key !== "Enter") return;
                        e.preventDefault();
                        void aplicar.executar();
                      }}
                      maxLength={40}
                      autoComplete="off"
                      autoCapitalize="characters"
                      spellCheck={false}
                    />
                  </Field>
                  <Button type="button" onClick={() => void aplicar.executar()} carregando={aplicar.ocupado} disabled={!r.cupom.trim() || !plano || aplicar.ocupado}>
                    Aplicar cupom
                  </Button>
                </div>
                {cupomConferido?.ok && (
                  <p className="cad-nota" role="status">
                    {cupomConferido.texto}
                  </p>
                )}
              </>
            )}
            {chaveTurnstile && (
              <div className={`f ${erros.turnstile_token ? "has-error" : ""}`}>
                <span>Verificação de segurança</span>
                <Suspense fallback={<Spinner />}>
                  <Turnstile siteKey={chaveTurnstile} onToken={setDesafio} reiniciar={novoDesafio} />
                </Suspense>
                {erros.turnstile_token && <small className="err">{erros.turnstile_token}</small>}
              </div>
            )}
            {erro && <div className="alert" role="alert">{erro}</div>}
            {botoes(
              <Button className="primary big" carregando={criar.ocupado} disabled={criar.ocupado || !c || (!!chaveTurnstile && !desafio)}>
                {criar.ocupado ? "Criando…" : testeAmpliado ? "Iniciar período de teste" : c ? `Iniciar teste de ${contagem(c.teste_dias, "dia", "dias")}` : "Iniciar teste"}
              </Button>,
            )}
            <p className="cad-nota">Sem cartão de crédito.</p>
          </>
        )}
        {passo < 2 && erro && <div className="alert" role="alert">{erro}</div>}
      </form>
      <p className="auth-alt">
        Já tem conta? <Link to="/login">Entrar</Link>
      </p>
    </AuthLayout>
  );
}

function Resumo({ resumo, ciclo }: { resumo: NonNullable<ReturnType<typeof resumir>>; ciclo: Ciclo }) {
  const { plano, extras, valorPlano, valorServicos } = resumo;
  const periodo = ciclo === "anual" ? "por ano" : "por mês";
  let total = "";
  if (valorPlano !== null && valorServicos !== null) {
    if (ciclo === "mensal") total = `${dinheiro(valorPlano + valorServicos)} por mês`;
    // serviço só tem preço por mês: no anual os dois aparecem separados, sem multiplicar
    else total = valorServicos ? `${dinheiro(valorPlano)} por ano + ${dinheiro(valorServicos)} por mês` : `${dinheiro(valorPlano)} por ano`;
  }
  return (
    <section className="cad-resumo" aria-label="Resumo da assinatura" data-testid="resumo-assinatura">
      <h3>Resumo da assinatura</h3>
      <dl>
        <div>
          <dt>Plano {plano.nome}</dt>
          <dd>{valorPlano === null ? INDEFINIDO : `${dinheiro(valorPlano)} ${periodo}`}</dd>
        </div>
        {extras.map((s) => (
          <div key={s.codigo}>
            <dt>{s.nome}</dt>
            <dd>{precoDe(s.preco_mensal, "por mês")}</dd>
          </div>
        ))}
        {total && (
          <div className="cad-total">
            <dt>Total</dt>
            <dd>{total}</dd>
          </div>
        )}
      </dl>
    </section>
  );
}
