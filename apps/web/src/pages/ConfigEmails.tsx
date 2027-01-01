// Configurações › E-mails (também dentro de «Configurar o Nitrous»). Em arquivo próprio para o pedaço de Configurações caber no teto.
import { ApiError, type Schemas } from "@nitrous/api-client";
import { Envelope, EnvelopeSimple } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useState } from "react";
import { msgErro, msgErroLocal, temErrosDeCampo } from "../lib/erro";
import { digits } from "../lib/format";
import { useIrParaErro } from "../lib/ir-para-erro";
import { api, useMe } from "../lib/session";
import { acaoConflitoDeEdicao } from "../lib/versao-edicao";
import { SenhaInput } from "../ui/SenhaInput";
import { Field, Input, Select, Spinner, useConfirm, useToast } from "../ui/ui";
import { radiosTeclado } from "../ui/useAbasTeclado";
import { Head } from "./Configuracoes";
import { SemSalvarNoCelular } from "./secoesNoCelular";

type ConfigEmail = Schemas["ConfigEmailEmpresa"];
type FormEmail = {
  versao?: string; modo: "sistema" | "proprio"; host: string; porta: string; seguranca: "starttls" | "tls" | "nenhuma"; usuario: string; senha: string; remetente_email: string; remetente_nome: string };

const SEGURANCAS = [
  { value: "starttls", label: "STARTTLS (porta 587)" },
  { value: "tls", label: "TLS (porta 465)" },
  { value: "nenhuma", label: "Nenhuma (apenas para testes)" },
];

function doServidor(c: ConfigEmail): FormEmail {
  return { versao: c.atualizado_em, modo: c.modo, host: c.host, porta: String(c.porta), seguranca: c.seguranca as FormEmail["seguranca"], usuario: c.usuario, senha: "", remetente_email: c.remetente_email, remetente_nome: c.remetente_nome };
}

/** `semCabecalho`: dentro de «Configurar o Nitrous» (ONB-03), sem o título e as abas de Configurações. */
export function ConfigEmails({ semCabecalho }: { semCabecalho?: boolean } = {}) {
  const toast = useToast();
  const qc = useQueryClient();
  const me = useMe();
  const { confirm, node } = useConfirm();
  const cfg = useQuery({ queryKey: ["config-emails"], queryFn: () => api.call(api.client.GET("/config/emails")) });
  const tr = useQuery({ queryKey: ["config-emails-transporte"], queryFn: () => api.call(api.client.GET("/config/emails/transporte")) });
  const [externo, setExterno] = useState<"gmail" | "outlook" | null | undefined>(undefined);
  const [nomeRem, setNomeRem] = useState<string | null>(null);
  const [f, setF] = useState<FormEmail | null>(null);
  const [erros, setErros] = useState<Record<string, string>>({});
  const irParaErro = useIrParaErro();
  const [aviso, setAviso] = useState<{ ok: boolean; texto: string } | null>(null);
  const [ocupado, setOcupado] = useState(false);
  const form = f ?? (cfg.data ? doServidor(cfg.data) : null);
  const mudar = (parte: Partial<FormEmail>) => {
    if (!form) return;
    setF({ ...form, ...parte });
    setAviso(null);
  };
  const corpo = (x: FormEmail) => ({
    modo: x.modo,
    host: x.host.trim(),
    porta: Number(x.porta) || 0,
    seguranca: x.seguranca,
    usuario: x.usuario.trim(),
    senha: x.senha,
    remetente_email: x.remetente_email.trim(),
    remetente_nome: x.remetente_nome.trim(),
  });
  const falha = (e: unknown, padrao: string) => {
    if (e instanceof ApiError && temErrosDeCampo(e)) {
      setErros(e.fields);
      irParaErro();
    } else setAviso({ ok: false, texto: msgErroLocal(e, padrao) });
  };
  const salvar = async () => {
    if (!form) return;
    setErros({});
    setAviso(null);
    setOcupado(true);
    try {
      const novo = await api.call(api.client.PUT("/config/emails", { body: { ...corpo(form), versao: form.versao } }));
      qc.setQueryData(["config-emails"], novo);
      await qc.invalidateQueries({ queryKey: ["config-emails-transporte"] });
      setExterno(undefined);
      setF(null);
      toast(novo.modo === "proprio" ? "Os e-mails da empresa passam a ser enviados pelo seu servidor." : "Os e-mails passam a ser enviados pelo servidor do sistema.");
    } catch (e) {
      if (e instanceof ApiError) {
        const acao = acaoConflitoDeEdicao(e);
        if (acao) {
          toast(e.message, "erro", acao);
          return;
        }
      }
      falha(e, "Não foi possível salvar.");
    } finally {
      setOcupado(false);
    }
  };
  const testar = async () => {
    if (!form) return;
    const destino = me.data?.email ?? "o seu e-mail";
    const por = form.modo === "proprio" ? "o servidor informado (nada é salvo)" : "o servidor do sistema";
    if (!(await confirm("Enviar e-mail de teste?", `Um e-mail de teste será enviado para ${destino}, usando ${por}.`, "Enviar teste"))) return;
    setErros({});
    setAviso(null);
    setOcupado(true);
    try {
      const r = await api.call(api.client.POST("/config/emails/testar", { body: corpo(form) }));
      setAviso({ ok: true, texto: `E-mail de teste enviado para ${r.destinatario}. Confira a caixa de entrada.` });
    } catch (e) {
      falha(e, "Não foi possível enviar o teste.");
    } finally {
      setOcupado(false);
    }
  };
  const doTransporte = tr.data?.transporte === "gmail" || tr.data?.transporte === "outlook" ? tr.data.transporte : null;
  const ext = externo === undefined ? doTransporte : externo;
  const contaExt = ext ? tr.data?.contas.find((c) => c.provedor === ext) : undefined;
  const nomeExt = nomeRem ?? tr.data?.remetente_nome ?? "";
  const nomeProv = ext === "outlook" ? "Outlook" : "Gmail";
  const subtituloConta = (p: "gmail" | "outlook") => {
    const c = tr.data?.contas.find((x) => x.provedor === p);
    return c?.email || (c?.disponivel === false ? "Ainda não habilitado neste servidor" : "Conectar na Central de integrações");
  };
  const salvarExterno = async () => {
    if (!ext) return;
    setErros({});
    setAviso(null);
    setOcupado(true);
    try {
      const novo = await api.call(api.client.PUT("/config/emails/transporte", { body: { transporte: ext, remetente_nome: nomeExt.trim() } }));
      qc.setQueryData(["config-emails-transporte"], novo);
      // a escolha desliga o SMTP próprio e muda a versão dele: sem reler, o próximo «Salvar» do formulário daria conflito de edição
      await qc.invalidateQueries({ queryKey: ["config-emails"] });
      setF(null);
      setExterno(undefined);
      setNomeRem(null);
      toast(`Os e-mails da empresa passam a ser enviados pelo ${nomeProv}.`);
    } catch (e) {
      falha(e, "Não foi possível salvar.");
    } finally {
      setOcupado(false);
    }
  };
  const testarExterno = async () => {
    if (!ext) return;
    const destino = me.data?.email ?? "o seu e-mail";
    if (!(await confirm("Enviar e-mail de teste?", `Um e-mail de teste será enviado para ${destino}, pela conta do ${nomeProv} conectada.`, "Enviar teste"))) return;
    setAviso(null);
    setOcupado(true);
    try {
      const r = await api.call(api.client.POST("/config/emails/transporte/testar", { body: { transporte: ext } }));
      setAviso({ ok: true, texto: `E-mail de teste enviado de ${r.remetente} para ${r.destinatario}. Confira a caixa de entrada.` });
      await qc.invalidateQueries({ queryKey: ["config-emails-transporte"] });
    } catch (e) {
      falha(e, "Não foi possível enviar o teste.");
      await qc.invalidateQueries({ queryKey: ["config-emails-transporte"] });
    } finally {
      setOcupado(false);
    }
  };
  const proprio = form?.modo === "proprio" && !ext;
  return (
    <>
      {!semCabecalho && <Head titulo="E-mails" />}
      {node}
      <SemSalvarNoCelular sujo={f !== null || nomeRem !== null} />
      {cfg.isPending || !form ? (
        cfg.error ? (
          <p role="alert" className="note warn">
            Não foi possível carregar a configuração de e-mails.
          </p>
        ) : (
          <Spinner />
        )
      ) : (
        <div className="form-body" style={{ maxWidth: 860 }}>
          <section className="fsec reveal">
            <header>
              <h2>Servidor de envio de e-mails</h2>
              <p>Orçamentos, cobranças, notas e links que o sistema envia aos seus clientes.</p>
            </header>
            <div className="type-pick" style={{ gridTemplateColumns: "repeat(auto-fit, minmax(190px, 1fr))", maxWidth: 900, marginBottom: 0 }} role="radiogroup" aria-label="Enviar e-mails por" {...radiosTeclado()}>
              <button type="button" role="radio" aria-checked={!ext && !proprio} data-testid="email-modo-sistema" onClick={() => { setExterno(null); mudar({ modo: "sistema" }); }}>
                <Envelope className="ic" />
                <b>Servidor do sistema</b>
                <small>Nenhuma configuração necessária</small>
              </button>
              <button type="button" role="radio" aria-checked={proprio} data-testid="email-modo-proprio" onClick={() => { setExterno(null); mudar({ modo: "proprio" }); }}>
                <EnvelopeSimple className="ic" />
                <b>Servidor próprio (SMTP)</b>
                <small>Enviados pelo seu provedor, com o seu endereço</small>
              </button>
              <button type="button" role="radio" aria-checked={ext === "gmail"} data-testid="email-modo-gmail" onClick={() => setExterno("gmail")}>
                <EnvelopeSimple className="ic" />
                <b>Gmail</b>
                <small>{subtituloConta("gmail")}</small>
              </button>
              <button type="button" role="radio" aria-checked={ext === "outlook"} data-testid="email-modo-outlook" onClick={() => setExterno("outlook")}>
                <EnvelopeSimple className="ic" />
                <b>Outlook</b>
                <small>{subtituloConta("outlook")}</small>
              </button>
            </div>
          </section>
          {proprio && (
            <section className="fsec reveal" style={{ marginTop: 16 }}>
              <header>
                <h2>Seu servidor de e-mail</h2>
                <p>Solicite estes dados ao seu provedor (Gmail, Outlook, Locaweb…). A senha é armazenada de forma cifrada e não é exibida novamente.</p>
              </header>
              <div className="fgrid g4">
                <Field label="Servidor" req span={2} error={erros.host}>
                  <Input data-testid="email-host" value={form.host} onChange={(e) => mudar({ host: e.target.value })} placeholder="smtp.seuprovedor.com.br" autoComplete="off" />
                </Field>
                <Field label="Porta" req error={erros.porta}>
                  <Input data-testid="email-porta" inputMode="numeric" value={form.porta} onChange={(e) => mudar({ porta: digits(e.target.value) })} />
                </Field>
                <Field label="Segurança" req error={erros.seguranca}>
                  <Select data-testid="email-seguranca" options={SEGURANCAS} value={form.seguranca} onChange={(e) => mudar({ seguranca: e.target.value as FormEmail["seguranca"] })} />
                </Field>
                <Field label="Usuário" span={2} error={erros.usuario} hint="Deixe em branco se o servidor não exigir login.">
                  <Input data-testid="email-usuario" value={form.usuario} onChange={(e) => mudar({ usuario: e.target.value })} autoComplete="off" />
                </Field>
                <Field label="Senha" span={2} error={erros.senha} hint={cfg.data?.tem_senha ? "Há uma senha armazenada. Deixe em branco para mantê-la." : undefined}>
                  <SenhaInput data-testid="email-senha" value={form.senha} onChange={(e) => mudar({ senha: e.target.value })} placeholder={cfg.data?.tem_senha ? "••••••••" : ""} autoComplete="new-password" />
                </Field>
                <Field label="E-mail do remetente" req span={2} error={erros.remetente_email}>
                  <Input data-testid="email-remetente" kind="email" type="email" value={form.remetente_email} onChange={(e) => mudar({ remetente_email: e.target.value })} placeholder="contato@suaempresa.com.br" />
                </Field>
                <Field label="Nome do remetente" span={2} error={erros.remetente_nome}>
                  <Input data-testid="email-remetente-nome" value={form.remetente_nome} onChange={(e) => mudar({ remetente_nome: e.target.value })} placeholder="Sua Empresa" />
                </Field>
              </div>
              <p className="note" style={{ marginTop: 14 }}>
                Se o seu servidor falhar, o e-mail não é reenviado pelo servidor do sistema: o motivo é exibido e é possível tentar novamente. E-mails de segurança (como redefinição de senha) são sempre enviados pelo servidor do sistema.
              </p>
            </section>
          )}
          {ext && (
            <section className="fsec reveal" style={{ marginTop: 16 }} data-testid="email-externo">
              <header>
                <h2>Conta do {nomeProv}</h2>
                <p>Os e-mails são enviados pelo endereço da conta conectada. O Nitrous apenas envia: não lê nem exclui nada da sua caixa.</p>
              </header>
              {!contaExt?.conexao_id ? (
                <p className="note warn" role="status" data-testid="email-externo-sem-conta">
                  {contaExt?.disponivel === false ? `A conexão com o ${nomeProv} ainda não foi habilitada neste servidor.` : `Conecte a conta do ${nomeProv} na Central de integrações para usá-la aqui.`}{" "}
                  <Link to={"/configuracoes/integracoes" as never} search={{ app: ext } as never} data-testid="email-externo-conectar">Abrir a Central de integrações</Link>
                </p>
              ) : (
                <>
                  <p data-testid="email-externo-conta">
                    <b>{contaExt.email}</b> · {contaExt.estado === "conectada" ? "Conectada" : contaExt.estado === "reconectar" ? "Precisa reconectar" : "Com erro"}
                  </p>
                  {contaExt.erro && (
                    <p role="alert" className="note warn">
                      {contaExt.erro}
                    </p>
                  )}
                  <div className="fgrid g4">
                    <Field label="Nome do remetente" span={2} error={erros.remetente_nome} hint="Aparece ao lado do endereço. Opcional.">
                      <Input data-testid="email-externo-nome" value={nomeExt} maxLength={120} onChange={(e) => setNomeRem(e.target.value)} placeholder="Sua Empresa" />
                    </Field>
                  </div>
                </>
              )}
              <p className="note" style={{ marginTop: 14 }}>
                Se o {nomeProv} falhar (autorização revogada, limite diário de envio), o e-mail não é reenviado pelo servidor do sistema: o motivo é exibido e um aviso é enviado ao sino.
              </p>
            </section>
          )}
          {tr.error && (
            <p role="alert" className="note warn" style={{ marginTop: 16 }}>
              {msgErro(tr.error, "Não foi possível carregar as contas do Gmail e do Outlook.")}
            </p>
          )}
          {aviso && (
            <p role={aviso.ok ? "status" : "alert"} className={aviso.ok ? "note" : "note warn"} data-testid="email-aviso" style={{ marginTop: 16 }}>
              {aviso.texto}
            </p>
          )}
          <div style={{ marginTop: 16, display: "flex", gap: 8, flexWrap: "wrap" }}>
            <button className="btn" data-testid="email-testar" disabled={ocupado || (!!ext && !contaExt?.conexao_id)} onClick={ext ? testarExterno : testar}>
              Enviar e-mail de teste
            </button>
            <button className="btn primary" data-testid="email-salvar" disabled={ocupado || (!!ext && !contaExt?.conexao_id)} onClick={ext ? salvarExterno : salvar}>
              Salvar
            </button>
          </div>
        </div>
      )}
    </>
  );
}
