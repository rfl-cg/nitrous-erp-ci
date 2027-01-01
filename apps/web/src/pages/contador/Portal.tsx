import { ehSemPermissao, ehStatus, msgErro, temErrosDeCampo } from "../../lib/erro";
import "./contador.css";
import { ApiError } from "@nitrous/api-client";
import { useNavigate } from "@tanstack/react-router";
import { useQuery } from "@tanstack/react-query";
import { lazy, Suspense, useEffect, useState, type FormEvent } from "react";
import { apiConta, entrarConta, temConta } from "../../lib/contador";
import { brl, digits, contagem } from "../../lib/format";
import { useModoUI } from "../../shell/modo-ui";
import { VistaPorModo } from "../../lib/estado-da-tela";
import { Aviso, CampoCodigo, ListaCodigos, QrEChave } from "../../ui/DuasEtapasPartes";
import { AvisoAtualizar, ErroCarregar, ErroOpcoes, estadoDaLista } from "../../ui/ErroCarregar";
import { Field, Input, Select, Spinner } from "../../ui/ui";
import { SenhaInput } from "../../ui/SenhaInput";
import { useAbasTeclado } from "../../ui/useAbasTeclado";
import { useBaixarArquivo } from "../../ui/useBaixarArquivo";
import { AuthLayout } from "../Auth";
import ApuracaoUF, { semDadosUF } from "./ApuracaoUF";
import { fmtDataHoraCurta, fmtDiaISO as dia } from "../../lib/datas";
import {
  ABAS_PORTAL,
  MSG_PADRAO_CONTADOR,
  rotuloSped,
  rotuloXML,
  useContadorArquivos,
  useContadorCarteira,
  useContadorEmpresa,
  useContadorFechamento,
  useContadorSped,
  useContadorSpedContrib,
  useSairContador,
  type ResumoPortal,
} from "./contadorRegras";

const MSG_PADRAO = MSG_PADRAO_CONTADOR;
const quando = (iso: string) => fmtDataHoraCurta(iso);

const carregarPortalCelular = () => import("./celular/PortalCelular");
const CarteiraCelular = lazy(() => carregarPortalCelular().then((m) => ({ default: m.CarteiraCelular })));
const EmpresaCelular = lazy(() => carregarPortalCelular().then((m) => ({ default: m.EmpresaCelular })));

/** ROB-141: a entrada e o aceite já trazem o portal do celular; depois do envio, a carteira não depende de outro pedido à rede. */
function useAquecerPortalCelular() {
  const celular = useModoUI() === "celular";
  useEffect(() => {
    if (celular) void carregarPortalCelular().catch(() => undefined); // melhor-esforço: sem ele agora, a carteira pede outra vez
  }, [celular]);
}

// ---------- Entrada: senha, 2FA e aceite do convite ----------

type Desafio = { estado: "verificar" | "configurar"; desafio: string };

function SegundaEtapa({ d, onConcluir }: { d: Desafio; onConcluir: () => void }) {
  const [config, setConfig] = useState<{ chave: string; uri: string } | null>(null);
  const [codigo, setCodigo] = useState("");
  const [recuperacao, setRecuperacao] = useState(false);
  const [erro, setErro] = useState("");
  const [busy, setBusy] = useState(false);
  const [codigos, setCodigos] = useState<string[] | null>(null);
  const [guardei, setGuardei] = useState(false);
  useEffect(() => {
    if (d.estado !== "configurar") return;
    apiConta.call(apiConta.client.POST("/contador/2fa/configurar", { body: { desafio: d.desafio } })).then(setConfig).catch((e) => setErro(msgErro(e, "Não foi possível concluir. Tente novamente.")));
  }, [d]);
  const enviar = async (c = codigo) => {
    if (busy) return;
    setBusy(true);
    setErro("");
    try {
      const r = await apiConta.call(apiConta.client.POST("/contador/2fa/verificar", { body: { desafio: d.desafio, codigo: c } }));
      entrarConta(r.access_token);
      if (r.codigos_recuperacao?.length) setCodigos(r.codigos_recuperacao);
      else onConcluir();
    } catch (e) {
      setErro(ehStatus(e, 401) ? "A verificação expirou. Entre novamente com e-mail e senha." : msgErro(e, "Não foi possível concluir. Tente novamente."));
      setCodigo("");
    } finally {
      setBusy(false);
    }
  };
  if (codigos) {
    return (
      <AuthLayout title="Armazene seus códigos de recuperação" sub="São usados caso você perca o celular.">
        <ListaCodigos codigos={codigos} guardei={guardei} onGuardei={setGuardei} />
        <button className="btn primary" disabled={!guardei} onClick={onConcluir} style={{ marginTop: 12 }}>Continuar</button>
      </AuthLayout>
    );
  }
  const configurar = d.estado === "configurar";
  return (
    <AuthLayout title="Verificação em duas etapas" sub={configurar ? "É obrigatória para o acesso do contador. Ative agora." : "Digite o código do seu aplicativo autenticador."}>
      {configurar && (config ? <QrEChave config={{ uri: config.uri, segredo_formatado: config.chave, conta: "Nitrous ERP" }} /> : <Spinner />)}
      <CampoCodigo valor={codigo} onChange={setCodigo} recuperacao={recuperacao} erro={erro} onCompleto={enviar} desabilitado={busy || (configurar && !config)} />
      <div className="ctd-acoes" style={{ marginTop: 12 }}>
        <button className="btn primary" disabled={busy || codigo.length < (recuperacao ? 9 : 6)} onClick={() => enviar()}>{configurar ? "Ativar e entrar" : "Entrar"}</button>
        {!configurar && <button className="btn ghost" onClick={() => { setRecuperacao(!recuperacao); setCodigo(""); }}>{recuperacao ? "Usar o aplicativo" : "Usar código de recuperação"}</button>}
      </div>
    </AuthLayout>
  );
}

export function ContadorEntrar() {
  const nav = useNavigate();
  const [email, setEmail] = useState("");
  const [senha, setSenha] = useState("");
  const [erro, setErro] = useState("");
  const [busy, setBusy] = useState(false);
  const [d, setD] = useState<Desafio | null>(null);
  useAquecerPortalCelular();
  if (temConta()) { void nav({ to: "/contador" }); }
  if (d) return <SegundaEtapa d={d} onConcluir={() => nav({ to: "/contador" })} />;
  const enviar = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErro("");
    try {
      setD(await apiConta.call(apiConta.client.POST("/contador/login", { body: { email, senha } })));
    } catch (err) {
      setErro(msgErro(err, "Não foi possível concluir. Tente novamente."));
    } finally {
      setBusy(false);
    }
  };
  return (
    <AuthLayout title="Portal do contador" sub="Entre com o e-mail e a senha que você criou ao aceitar o convite.">
      <form className="auth-form" onSubmit={enviar}>
        {erro && <div className="alert" role="alert">{erro}</div>}
        <Field label="E-mail"><Input kind="email" type="email" autoComplete="username" value={email} onChange={(e) => setEmail(e.target.value)} /></Field>
        <Field label="Senha"><SenhaInput autoComplete="current-password" value={senha} onChange={(e) => setSenha(e.target.value)} /></Field>
        <button className="btn primary" disabled={busy || !email || !senha}>Entrar</button>
      </form>
    </AuthLayout>
  );
}

export function ContadorAceitar() {
  const nav = useNavigate();
  const token = new URLSearchParams(window.location.search).get("token") ?? "";
  const info = useQuery({ queryKey: ["contador-convite", token], queryFn: () => apiConta.call(apiConta.client.POST("/contador/convites/ver", { body: { token } })), retry: false, enabled: token.length >= 10 });
  const [f, setF] = useState({ senha: "", confirmar: "", telefone: "", escritorio: "", cnpj_escritorio: "", crc: "", cpf: "" });
  const [erros, setErros] = useState<Record<string, string>>({});
  const [erro, setErro] = useState("");
  const [busy, setBusy] = useState(false);
  const [d, setD] = useState<Desafio | null>(null);
  useAquecerPortalCelular();
  if (d) return <SegundaEtapa d={d} onConcluir={() => nav({ to: "/contador" })} />;
  if (token.length < 10 || info.error) {
    return <AuthLayout title="Convite indisponível" sub="Este convite expirou, já foi usado ou foi cancelado. Solicite à empresa o envio de outro."><a className="btn" href="/contador">Ir para o portal</a></AuthLayout>;
  }
  if (!info.data) return <AuthLayout title="Aceitar convite" sub=""><Spinner /></AuthLayout>;
  const novo = !info.data.conta_existe;
  const enviar = async (e: FormEvent) => {
    e.preventDefault();
    setErros({});
    setErro("");
    if (novo && f.senha !== f.confirmar) { setErros({ confirmar: "As senhas não conferem." }); return; }
    setBusy(true);
    try {
      setD(await apiConta.call(apiConta.client.POST("/contador/convites/aceitar", { body: { token, senha: f.senha, telefone: f.telefone, escritorio: f.escritorio, cnpj_escritorio: f.cnpj_escritorio, crc: f.crc, cpf: f.cpf } })));
    } catch (err) {
      if (err instanceof ApiError && temErrosDeCampo(err)) setErros(err.fields);
      else setErro(msgErro(err, "Não foi possível concluir. Tente novamente."));
    } finally {
      setBusy(false);
    }
  };
  return (
    <AuthLayout title="Aceitar convite" sub={`${info.data.empresa} convidou você, ${info.data.nome}, para acessar a contabilidade dela no Nitrous.`}>
      <form className="auth-form" onSubmit={enviar} noValidate>
        {erro && <div className="alert" role="alert">{erro}</div>}
        <Field label="E-mail"><Input value={info.data.email} readOnly /></Field>
        <Field label={novo ? "Crie uma senha" : "Sua senha"} req error={erros.senha} hint={novo ? "Pelo menos 12 caracteres." : "Você já tem conta: digite a senha dela."}><SenhaInput autoComplete={novo ? "new-password" : "current-password"} value={f.senha} onChange={(e) => setF({ ...f, senha: e.target.value })} /></Field>
        {novo && (
          <>
            <Field label="Confirme a senha" req error={erros.confirmar}><SenhaInput autoComplete="new-password" value={f.confirmar} onChange={(e) => setF({ ...f, confirmar: e.target.value })} /></Field>
            <Field label="Escritório" req error={erros.escritorio}><Input value={f.escritorio} onChange={(e) => setF({ ...f, escritorio: e.target.value })} /></Field>
            <Field label="CNPJ do escritório" error={erros.cnpj_escritorio} hint="Entra em «XML autorizados» da empresa, para você baixar as notas no portal nacional."><Input kind="cpfcnpj" value={f.cnpj_escritorio} onChange={(e) => setF({ ...f, cnpj_escritorio: e.target.value })} /></Field>
            <Field label="CPF do contador" req error={erros.cpf} hint="Vai no registro 0100 do SPED."><Input kind="cpfcnpj" value={f.cpf} onChange={(e) => setF({ ...f, cpf: e.target.value })} /></Field>
            <Field label="CRC"><Input value={f.crc} onChange={(e) => setF({ ...f, crc: e.target.value })} /></Field>
            <Field label="Telefone"><Input kind="telefone" value={f.telefone} onChange={(e) => setF({ ...f, telefone: e.target.value })} /></Field>
          </>
        )}
        <Aviso>Em seguida, ative a verificação em duas etapas: ela é obrigatória.</Aviso>
        <button className="btn primary" disabled={busy || !f.senha}>Aceitar convite</button>
      </form>
    </AuthLayout>
  );
}

// ---------- Carteira ----------

function Topo({ children }: { children?: React.ReactNode }) {
  const { sair, saindo } = useSairContador();
  return (
    <header className="ctd-topo">
      <img className="logo logo-claro" src="/logo.svg" alt="nitrous" />
      <b>Portal do contador</b>
      <span className="grow" />
      {children}
      <button className="btn ghost" onClick={() => void sair()} disabled={saindo}>Sair</button>
    </header>
  );
}

function ContadorCarteiraDeMesa() {
  const { nav, mes, setMes, carteira } = useContadorCarteira();
  const { data, isPending, error } = carteira;
  return (
    <div className="ctd">
      <Topo />
      <main className="ctd-corpo">
        <div className="ctd-barra">
          <div><h1>Carteira</h1><p className="muted">As empresas que convidaram você e o andamento do mês.</p></div>
          <Field label="Competência"><Input type="month" value={mes} onChange={(e) => e.target.value && setMes(e.target.value)} /></Field>
        </div>
        {isPending && <Spinner />}
        {error && <div className="ctd-erro" role="alert">{msgErro(error, MSG_PADRAO)}</div>}
        {data && data.empresas.length === 0 && <div className="ctd-card"><b>Nenhuma empresa na carteira</b><p className="muted">Quando uma empresa convidar você e você aceitar o convite, ela aparece aqui.</p></div>}
        <div className="ctd-grade">
          {data?.empresas.map((e) => (
            <article key={e.tenant_id} className="ctd-card ctd-emp" data-testid="carteira-empresa">
              <div><h2>{e.empresa}</h2><small>{e.cnpj}{e.regime ? ` · ${e.regime}` : ""}</small></div>
              <dl>
                <dt>Notas de saída</dt><dd>{e.notas_saida}</dd>
                <dt>Notas de entrada</dt><dd>{e.notas_entrada}</dd>
                <dt>Pacote de XML</dt><dd><span className={`ctd-selo ${rotuloXML[e.xml_status]?.[1] ?? ""}`}>{rotuloXML[e.xml_status]?.[0] ?? e.xml_status}</span></dd>
                <dt>SPED ICMS/IPI</dt><dd><span className={`ctd-selo ${rotuloSped[e.sped_icms_status]?.[1] ?? ""}`}>{rotuloSped[e.sped_icms_status]?.[0] ?? e.sped_icms_status}</span></dd>
                <dt>Período</dt><dd><span className={`ctd-selo ${e.periodo_fechado ? "ok" : ""}`}>{e.periodo_fechado ? "Fechado" : "Aberto"}</span></dd>
              </dl>
              <button className="btn primary" onClick={() => nav({ to: "/contador/empresa/$tenantId", params: { tenantId: e.tenant_id }, search: { mes } as never })}>Abrir empresa</button>
            </article>
          ))}
        </div>
      </main>
    </div>
  );
}

export function ContadorCarteira() {
  return <VistaPorModo mesa={<ContadorCarteiraDeMesa />} celular={<CarteiraCelular />} />;
}

// ---------- Empresa ----------

// CT-06, CT-08 e CT-09: telas carregadas só quando a aba abre (o portal inicial não cresce).
const Conferencia = lazy(() => import("./Conferencia").then((m) => ({ default: m.Conferencia })));
const PlanoDeContas = lazy(() => import("./Conferencia").then((m) => ({ default: m.PlanoDeContas })));
const ExportacaoLayouts = lazy(() => import("./ExportacaoLayouts").then((m) => ({ default: m.ExportacaoLayouts })));
const PendenciasAba = lazy(() => import("./Conferencia").then((m) => ({ default: m.PendenciasAba })));

function ContadorEmpresaDeMesa({ tenantId }: { tenantId: string }) {
  const { nav, mes, setMes, aba, setAba, recusado, falhaAbrir, tentarDeNovoAbrir, resumo } = useContadorEmpresa(tenantId);
  const abas = useAbasTeclado(ABAS_PORTAL.map(([k]) => k), aba);
  const r = resumo.data;
  const falhou = falhaAbrir !== null ? { error: falhaAbrir, refetch: tentarDeNovoAbrir } : estadoDaLista(resumo, false) === "erro" && !ehSemPermissao(resumo.error) ? resumo : null;
  return (
    <div className="ctd">
      <Topo><button className="btn" onClick={() => nav({ to: "/contador" })}>Carteira</button></Topo>
      <main className="ctd-corpo">
        {recusado ? <div className="ctd-erro" role="alert">{recusado}</div> : falhou ? <ErroCarregar q={falhou} oque="a empresa" /> : !r ? <Spinner /> : (
          <>
            <div className="ctd-barra">
              <div><h1>{r.empresa}</h1><small>{r.lojas.map((l) => `${l.nome} · ${l.cnpj}${l.ie ? ` · IE ${l.ie}` : ""}`).join(" | ")}</small></div>
              <Field label="Competência"><Input type="month" value={mes} onChange={(e) => e.target.value && setMes(e.target.value)} /></Field>
            </div>
            <div className="ctd-abas" role="tablist" {...abas.lista}>
              {ABAS_PORTAL.map(([k, l]) => (
                <button key={k} role="tab" aria-selected={aba === k} onClick={() => setAba(k)} data-testid={`aba-${k}`} {...abas.aba(k)}>{l}</button>
              ))}
            </div>
            {aba === "arquivos" && <Arquivos mes={mes} resumo={r} />}
            {aba === "sped" && (<><Sped mes={mes} resumo={r} /><SpedContrib mes={mes} resumo={r} /></>)}
            <Suspense fallback={<Spinner />}>
              {aba === "conferencia" && <Conferencia mes={mes} resumo={r} />}
              {aba === "plano" && <PlanoDeContas resumo={r} />}
              {aba === "pendencias" && <PendenciasAba mes={mes} resumo={r} irPara={setAba} />}
            </Suspense>
            {aba === "fechamento" && <Fechamento mes={mes} resumo={r} />}
          </>
        )}
      </main>
    </div>
  );
}

export function ContadorEmpresa(props: { tenantId: string }) {
  return <VistaPorModo mesa={<ContadorEmpresaDeMesa {...props} />} celular={<EmpresaCelular {...props} />} />;
}

export function Arquivos({ mes, resumo }: { mes: string; resumo: ResumoPortal }) {
  const { baixar, baixando } = useBaixarArquivo({ cliente: "apiEmpresa" });
  const { erro, pacotes, pode, doMes, gerarPacote, gerandoPacote, exportar, exportando, exportacoes } = useContadorArquivos(mes, resumo);
  return (
    <>
      {erro && <div className="ctd-erro" role="alert">{erro}</div>}
      <section className="ctd-card" aria-label="Pacote de XML">
        <h2>Pacote de XML do mês</h2>
        <p className="muted">NF-e, NFC-e e NFS-e emitidas, NF-e recebidas e eventos, com o resumo em PDF e CSV. Gerado no momento, a partir das notas da empresa.</p>
        <div className="ctd-acoes">{pode ? <button className="btn primary" onClick={() => void gerarPacote()} disabled={gerandoPacote} data-testid="gerar-pacote">Gerar pacote de {dia(mes)}</button> : <Aviso tipo="warn">A empresa não liberou «Gerar arquivos».</Aviso>}</div>
        {estadoDaLista(pacotes, false) === "erro" ? <ErroCarregar q={pacotes} oque="os pacotes de XML" /> : (<>
        <AvisoAtualizar q={pacotes} />
        <ul className="ctd-lista">
          {doMes.map((p) => (
            <li key={p.id} data-testid="pacote-item"><div><b>{p.nome_arquivo || p.mes_nome}</b><small>{p.situacao === "gerando" ? `Gerando… ${p.progresso}/${p.total}` : `${p.qtd_xml} XML · ${p.qtd_eventos} eventos · ${quando(p.criado_em)}`}</small></div>
              {p.arquivo_disponivel && <button className="btn" onClick={() => baixar(`/contador/pacotes/${p.id}/arquivo`, { falha: MSG_PADRAO })} disabled={baixando}>Baixar ZIP</button>}</li>
          ))}
          {doMes.length === 0 && <li><div className="muted">Nenhum pacote deste mês ainda.</div></li>}
        </ul>
        </>)}
      </section>
      <section className="ctd-card" aria-label="Exportação contábil">
        <h2>Exportação contábil (CSV genérico)</h2>
        <p className="muted">Lançamentos do mês: data, conta débito, conta crédito, valor, histórico. Baixas do financeiro pelo plano de contas e notas por contas de apoio (Clientes, Receita de vendas, Estoque, Fornecedores). O sistema contábil do escritório faz a escrituração.</p>
        <div className="ctd-acoes">{pode && <button className="btn primary" onClick={() => void exportar()} disabled={exportando} data-testid="gerar-exportacao">Gerar exportação</button>}</div>
        <ul className="ctd-lista">
          {exportacoes.map((g) => (
            <li key={g.id} data-testid="exportacao-item"><div><b>{g.nome_arquivo}</b><small>{String((g.resumo as Record<string, unknown>).lancamentos ?? 0)} lançamentos · {quando(g.criado_em)}</small></div>
              <button className="btn" onClick={() => baixar(`/contador/arquivos/${g.id}/arquivo`, { falha: MSG_PADRAO })} disabled={baixando}>Baixar CSV</button></li>
          ))}
        </ul>
      </section>
      <Suspense fallback={<Spinner />}><ExportacaoLayouts mes={mes} resumo={resumo} /></Suspense>
    </>
  );
}

export function Sped({ mes, resumo }: { mes: string; resumo: ResumoPortal }) {
  const { baixar, baixando } = useBaixarArquivo({ cliente: "apiEmpresa" });
  const { erro, loja, setLoja, inv, setInv, codRec, setCodRec, venc, setVenc, vencFecep, setVencFecep, saldo, setSaldo, porUF, setPorUF, pode, apuraUF, dispensada, rodar, rodando, marcar, marcando, mostrado, apuracao } = useContadorSped(mes, resumo);
  return (
    <>
      {erro && <div className="ctd-erro" role="alert">{erro}</div>}
      <section className="ctd-card" aria-label="SPED EFD ICMS/IPI">
        <h2>SPED EFD ICMS/IPI</h2>
        <p className="muted">Blocos 0, C, E, H e 9 para comércio (D, G e K são gerados apenas com abertura e encerramento). A checagem indica as pendências antes da geração. O Nitrous gera o arquivo; você valida no PVA e transmite com o seu certificado.</p>
        <div className="ctd-form">
          <Field label="Estabelecimento (uma IE por arquivo)"><Select value={loja} onChange={(e) => { setLoja(e.target.value); setPorUF(semDadosUF); }} options={resumo.lojas.map((l) => ({ value: l.id, label: `${l.nome} · IE ${l.ie || "—"}` }))} /></Field>
          <Field label="Código da receita (COD_REC)" hint="Do ICMS a recolher, na UF."><Input value={codRec} onChange={(e) => setCodRec(e.target.value)} /></Field>
          <Field label="Vencimento do ICMS"><Input type="date" value={venc} onChange={(e) => setVenc(e.target.value)} /></Field>
          <Field label="Vencimento do FECEP (BA)" hint="DAE 2036; vazio = o vencimento do ICMS."><Input type="date" value={vencFecep} onChange={(e) => setVencFecep(e.target.value)} /></Field>
          <Field label="Saldo credor anterior (R$)" hint="Vazio: o do SPED anterior gerado aqui."><Input kind="moeda" value={saldo} onChange={(e) => setSaldo(e.target.value)} /></Field>
        </div>
        <label style={{ display: "flex", gap: 10, alignItems: "center", minHeight: 44 }}><input type="checkbox" checked={inv} onChange={(e) => setInv(e.target.checked)} style={{ width: 22, height: 22 }} /> Incluir o inventário (bloco H){mes.endsWith("-02") ? ": em fevereiro, aplica-se o de 31/12" : ""}</label>
        {apuraUF && <ApuracaoUF dados={porUF} onChange={setPorUF} resultado={mostrado?.loja_id === loja ? (mostrado.resumo as { difal_st?: Parameters<typeof ApuracaoUF>[0]["resultado"] }).difal_st : undefined} />}
        {dispensada && <Aviso tipo="warn"><span data-testid="sped-dispensada">Esta loja é do Simples Nacional e está dispensada da EFD ICMS/IPI (Protocolo ICMS 03/2011, cláusula segunda; RICMS-BA, art. 248): o ICMS vai no DAS. Se a UF ou o fisco exigir o arquivo, a empresa ativa «EFD obrigatória» em Fiscal › Configurações.</span></Aviso>}
        {pode ? (
          <div className="ctd-acoes">
            <button className="btn" onClick={() => void rodar(false)} disabled={!loja || dispensada || rodando} data-testid="sped-checar">Verificar antes de gerar</button>
            <button className="btn primary" onClick={() => void rodar(true)} disabled={!loja || dispensada || rodando} data-testid="sped-gerar">Gerar SPED</button>
          </div>
        ) : <Aviso tipo="warn">A empresa precisa liberar «Gerar arquivos» e «Ver notas fiscais».</Aviso>}
      </section>
      {mostrado && (
        <section className="ctd-card" aria-label="Resultado" data-testid="sped-resultado">
          <h2>{mostrado.gerado ? "Arquivo gerado" : "Checagem"}: {contagem(mostrado.bloqueantes, "pendência que bloqueia", "pendências que bloqueiam")}, {contagem(mostrado.avisos, "aviso", "avisos")}</h2>
          {apuracao && <small>ICMS: débitos {brl(apuracao.icms_debitos)} · créditos {brl(apuracao.icms_creditos)} · a recolher {brl(apuracao.icms_recolher)} · saldo credor a transportar {brl(apuracao.saldo_credor_transportar)}. {apuracao.guia}</small>}
          {mostrado.pendencias.length > 0 && (
            <ul className="ctd-pend ctd-lista" aria-label="Pendências">
              {mostrado.pendencias.map((p, i) => (<li key={i} className={p.gravidade}><b>{p.gravidade === "bloqueante" ? "Bloqueia" : "Aviso"}</b><span>{p.texto}{p.referencia ? ` (${p.referencia})` : ""}</span></li>))}
            </ul>
          )}
          {mostrado.gerado && (
            <div className="ctd-acoes">
              <button className="btn primary" onClick={() => baixar(`/contador/arquivos/${mostrado.id}/arquivo`, { falha: MSG_PADRAO })} disabled={baixando} data-testid="sped-baixar">Baixar {mostrado.nome_arquivo}</button>
              <button className="btn" onClick={() => void marcar(mostrado.id, !mostrado.validado_pva)} disabled={marcando}>{mostrado.validado_pva ? "Desmarcar «validado no PVA»" : "Marcar como validado no PVA"}</button>
            </div>
          )}
          <p className="ctd-nota">SHA-256 {mostrado.sha256 || "—"} · versão do leiaute {mostrado.versao_leiaute}</p>
        </section>
      )}
    </>
  );
}

const natBC = [["04", "Energia elétrica e térmica"], ["05", "Aluguel de prédios"], ["06", "Aluguel de máquinas e equipamentos"], ["07", "Armazenagem e frete na venda"], ["08", "Arrendamento mercantil"], ["13", "Outras operações com direito a crédito"]] as const;
const cstsNaoTrib = [["04", "Monofásica (revenda)"], ["06", "Alíquota zero"], ["07", "Isenta"], ["08", "Sem incidência"], ["09", "Com suspensão"]] as const;

export function SpedContrib({ mes, resumo }: { mes: string; resumo: ResumoPortal }) {
  const { baixar, baixando } = useBaixarArquivo({ cliente: "apiEmpresa" });
  const { erro, contas, setContas, nat, setNat, escolhas, setEscolhas, pode, podeCats, cats, regras, regrasFalhou, rodar, rodando, marcar, marcando, mostrado, ap } = useContadorSpedContrib(mes, resumo);
  return (
    <>
      {erro && <div className="ctd-erro" role="alert">{erro}</div>}
      <section className="ctd-card" aria-label="EFD Contribuições">
        <h2>EFD Contribuições (PIS e Cofins)</h2>
        <p className="muted">Lucro Real, regime não cumulativo (1,65% e 7,6%). Blocos 0, A, C, F, M, 1 e 9 da empresa inteira (todas as lojas com CNPJ), com a apuração e o saldo de créditos. O Nitrous gera o arquivo; você valida no PVA da EFD Contribuições e transmite com o seu certificado.</p>
        <div className="ctd-form">
          <Field label="Conta da receita de vendas (COD_CTA)" hint="Do plano de contas do escritório."><Input value={contas.receita} onChange={(e) => setContas({ ...contas, receita: e.target.value })} data-testid="contrib-conta-receita" /></Field>
          <Field label="Conta da receita de serviços"><Input value={contas.servicos} onChange={(e) => setContas({ ...contas, servicos: e.target.value })} /></Field>
          <Field label="Conta das compras para revenda"><Input value={contas.compras} onChange={(e) => setContas({ ...contas, compras: e.target.value })} /></Field>
          <Field label="Conta das despesas com crédito (bloco F)"><Input value={contas.despesa} onChange={(e) => setContas({ ...contas, despesa: e.target.value })} /></Field>
        </div>
        <details>
          <summary style={{ minHeight: 44, display: "flex", alignItems: "center" }}>Receitas não tributadas: natureza da receita (NAT_REC)</summary>
          <p className="muted">Apenas para vendas com CST 04, 06, 07, 08 ou 09. O código vem das Tabelas 4.3.10 a 4.3.17 do Portal do SPED.</p>
          <div className="ctd-form">
            {cstsNaoTrib.map(([cst, nome]) => (<Field key={cst} label={`CST ${cst}: ${nome}`}><Input value={nat[cst] ?? ""} maxLength={3} inputMode="numeric" onChange={(e) => setNat({ ...nat, [cst]: digits(e.target.value) })} /></Field>))}
          </div>
        </details>
        <ErroOpcoes q={cats} oque="as categorias com direito a crédito" />
        <ErroOpcoes q={regras} oque="as categorias já selecionadas para o crédito" />
        {podeCats && (
          <details>
            <summary style={{ minHeight: 44, display: "flex", alignItems: "center" }}>Despesas com direito a crédito (bloco F){Object.keys(escolhas).length ? `: ${contagem(Object.keys(escolhas).length, "categoria", "categorias")}` : ""}</summary>
            <p className="muted">Selecione as categorias do plano de contas que geram crédito (aluguel, energia, frete na venda...). Não marque o que já é registrado por nota fiscal de compra. A seleção é aplicada aos meses seguintes.</p>
            <ul className="ctd-lista">
              {cats.data?.map((c) => (
                <li key={c.id}>
                  <label style={{ display: "flex", gap: 10, alignItems: "center", minHeight: 44, flex: 1 }}>
                    <input type="checkbox" style={{ width: 22, height: 22 }} checked={c.id in escolhas} onChange={(e) => { const n = { ...escolhas }; if (e.target.checked) n[c.id] = "05"; else delete n[c.id]; setEscolhas(n); }} />
                    <span>{c.codigo} {c.nome}</span>
                  </label>
                  {c.id in escolhas && <Select value={escolhas[c.id]} aria-label={`Natureza do crédito de ${c.codigo} ${c.nome}`} onChange={(e) => setEscolhas({ ...escolhas, [c.id]: e.target.value })} options={natBC.map(([v, l]) => ({ value: v, label: `${v} ${l}` }))} />}
                </li>
              ))}
            </ul>
          </details>
        )}
        {pode ? (
          <div className="ctd-acoes">
            <button className="btn" onClick={() => void rodar(false)} disabled={regrasFalhou || rodando} data-testid="contrib-checar">Verificar antes de gerar</button>
            <button className="btn primary" onClick={() => void rodar(true)} disabled={regrasFalhou || rodando} data-testid="contrib-gerar">Gerar EFD Contribuições</button>
          </div>
        ) : <Aviso tipo="warn">A empresa precisa liberar «Gerar arquivos» e «Ver notas fiscais».</Aviso>}
      </section>
      {mostrado && (
        <section className="ctd-card" aria-label="Resultado da EFD Contribuições" data-testid="contrib-resultado">
          <h2>{mostrado.gerado ? "Arquivo gerado" : "Checagem"}: {contagem(mostrado.bloqueantes, "pendência que bloqueia", "pendências que bloqueiam")}, {contagem(mostrado.avisos, "aviso", "avisos")}</h2>
          {ap && <small>PIS: contribuição {brl(ap.pis_contribuicao)} · crédito {brl(ap.pis_credito)} · a recolher {brl(ap.pis_recolher)}. Cofins: contribuição {brl(ap.cofins_contribuicao)} · crédito {brl(ap.cofins_credito)} · a recolher {brl(ap.cofins_recolher)}. {ap.guia}</small>}
          {mostrado.pendencias.length > 0 && (
            <ul className="ctd-pend ctd-lista" aria-label="Pendências">
              {mostrado.pendencias.map((p, i) => (<li key={i} className={p.gravidade}><b>{p.gravidade === "bloqueante" ? "Bloqueia" : "Aviso"}</b><span>{p.texto}{p.referencia ? ` (${p.referencia})` : ""}</span></li>))}
            </ul>
          )}
          {mostrado.gerado && (
            <div className="ctd-acoes">
              <button className="btn primary" onClick={() => baixar(`/contador/arquivos/${mostrado.id}/arquivo`, { falha: MSG_PADRAO })} disabled={baixando} data-testid="contrib-baixar">Baixar {mostrado.nome_arquivo}</button>
              <button className="btn" onClick={() => void marcar(mostrado.id, !mostrado.validado_pva)} disabled={marcando}>{mostrado.validado_pva ? "Desmarcar «validado no PVA»" : "Marcar como validado no PVA"}</button>
            </div>
          )}
          <p className="ctd-nota">SHA-256 {mostrado.sha256 || "—"} · versão do leiaute {mostrado.versao_leiaute}</p>
        </section>
      )}
    </>
  );
}

const areas = [["vendas", "Vendas"], ["compras", "Compras"], ["financeiro", "Financeiro"], ["estoque", "Estoque"]] as const;

export function Fechamento({ mes, resumo }: { mes: string; resumo: ResumoPortal }) {
  const celular = useModoUI() === "celular";
  const { erro, avisos, motivo, setMotivo, pode, fechar, fechando, reabrir, reabrindo, node } = useContadorFechamento(mes, resumo, celular);
  return (
    <>
      {node}
      {erro && <div className="ctd-erro" role="alert">{erro}</div>}
      <section className="ctd-card" aria-label="Fechamento do período">
        <h2>Fechamento de {dia(mes)}</h2>
        <p className="muted">Fechar o mês bloqueia vendas, compras, financeiro e estoque na empresa até o último dia do mês. É o mesmo fechamento de período que a empresa já usa.</p>
        <ul className="ctd-lista">
          {areas.map(([k, l]) => (<li key={k}><div><b>{l}</b></div><span className={`ctd-selo ${resumo.fechado_ate[k] ? "ok" : ""}`} data-testid={`area-${k}`}>{resumo.fechado_ate[k] ? `Fechado até ${dia(resumo.fechado_ate[k])}` : "Aberto"}</span></li>))}
        </ul>
        {avisos.length > 0 && (<div className="ctd-aviso" role="alert"><b>Antes de fechar</b><ul>{avisos.map((a) => <li key={a.codigo}>{a.texto}</li>)}</ul><div className="ctd-acoes"><button className="btn primary" onClick={() => void fechar(true)} disabled={fechando}>Fechar mesmo assim</button></div></div>)}
        {pode ? (
          <>
            <div className="ctd-acoes"><button className="btn primary" onClick={() => void fechar(false)} disabled={resumo.periodo_fechado || fechando} data-testid="fechar-periodo">Fechar o mês</button></div>
            <div className="ctd-form">
              <Field label="Motivo para reabrir"><Input value={motivo} maxLength={300} onChange={(e) => setMotivo(e.target.value)} /></Field>
              <div><button className="btn" onClick={() => void reabrir()} disabled={motivo.trim().length < 3 || !resumo.periodo_fechado || reabrindo} data-testid="reabrir-periodo">Reabrir o mês</button></div>
            </div>
          </>
        ) : <Aviso tipo="warn">A empresa não liberou «Fechar e reabrir o período».</Aviso>}
      </section>
    </>
  );
}
