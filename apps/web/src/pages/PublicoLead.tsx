import "./vendas/pesquisa-publica.css";
import "./publico-lead.css";
import { CheckCircle } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { lazy, Suspense, useState } from "react";
import { ehStatus, temErrosDeCampo } from "../lib/erro";
import { chamarPublico, clientePublico, linkSemDocumento } from "../lib/publico";
import { EmailInput } from "../ui/EmailInput";
import { ErroCarregar, estadoDaLista } from "../ui/ErroCarregar";
import { Spinner } from "../ui/ui";

const Turnstile = lazy(() => import("../ui/Turnstile"));

type Campos = { nome: string; telefone: string; email: string; cidade: string; uf: string; bairro: string; mensagem: string };
const vazio: Campos = { nome: "", telefone: "", email: "", cidade: "", uf: "", bairro: "", mensagem: "" };

/** CRM-G10: formulário público de leads (sem login). O link é o único acesso; nada da empresa aparece além do título e do texto que ela escolheu. */
export function PublicoLead({ token }: { token: string }) {
  const q = useQuery({ queryKey: ["lead-publico", token], retry: false, staleTime: Infinity, queryFn: () => chamarPublico(clientePublico.GET("/publico/leads/{token}", { params: { path: { token } } })) });
  const [f, setF] = useState<Campos>(vazio);
  const [aceite, setAceite] = useState(false);
  const [robo, setRobo] = useState(""); // isca: a pessoa nunca vê este campo
  const [desafio, setDesafio] = useState("");
  const [rodada, setRodada] = useState(0);
  const [erros, setErros] = useState<Record<string, string>>({});
  const [aviso, setAviso] = useState("");
  const [enviando, setEnviando] = useState(false);
  const [enviado, setEnviado] = useState(false);
  const p = q.data;
  const muda = (c: Partial<Campos>) => setF((x) => ({ ...x, ...c }));
  const chave = p?.turnstile_site_key ?? "";

  async function enviar() {
    if (enviando || !p) return;
    const novos: Record<string, string> = {};
    if (!f.nome.trim()) novos.nome = "Informe seu nome.";
    if (!f.telefone.trim() && !f.email.trim()) novos.telefone = p.pedir_email ? "Informe um telefone ou e-mail." : "Informe um telefone.";
    if (!aceite) novos.consentimento = "Aceite o contato para enviar.";
    setErros(novos);
    setAviso("");
    if (Object.keys(novos).length) return;
    if (chave && !desafio) {
      setAviso("Aguarde a verificação de segurança terminar.");
      return;
    }
    setEnviando(true);
    try {
      await chamarPublico(clientePublico.POST("/publico/leads/{token}", {
        params: { path: { token } },
        body: {
          nome: f.nome.trim(), telefone: f.telefone.trim() || undefined, email: f.email.trim() || undefined, cidade: f.cidade.trim() || undefined,
          uf: f.uf.trim() || undefined, bairro: f.bairro.trim() || undefined, mensagem: f.mensagem.trim() || undefined,
          consentimento: aceite, site: robo || undefined, turnstile_token: desafio || undefined,
        },
      }));
      setEnviado(true);
    } catch (e) {
      if (ehStatus(e, 422) && temErrosDeCampo(e)) setErros(e.fields);
      else setAviso(ehStatus(e, 429) ? "Muitas tentativas. Espere um pouco e envie de novo." : "Não foi possível enviar agora. Seus dados continuam aqui; tente de novo.");
      setDesafio("");
      setRodada((n) => n + 1); // o token do desafio vale uma vez só
    } finally {
      setEnviando(false);
    }
  }

  if (!p && estadoDaLista(q, false) === "erro" && !linkSemDocumento(q.error))
    return <main className="pesquisa-pub"><ErroCarregar q={q} oque="o formulário" /></main>;
  if (!p && q.isError)
    return (
      <main className="pesquisa-pub">
        <div className="pesquisa-card" role="alert">
          <h1>Este link não existe ou foi desativado.</h1>
          <p className="muted">Confira o endereço ou fale diretamente com a empresa.</p>
        </div>
      </main>
    );
  if (!p) return <Spinner />;
  if (enviado)
    return (
      <main className="pesquisa-pub">
        <div className="pesquisa-card pesquisa-obrigado" role="status" data-testid="lead-enviado">
          <CheckCircle className="pesquisa-ok" weight="fill" aria-hidden="true" />
          <h1>Recebemos seu contato!</h1>
          <p className="muted">Em breve alguém da equipe fala com você.</p>
        </div>
      </main>
    );
  const campo = (id: keyof Campos, rotulo: string, extra: { type?: string; auto?: string; inputMode?: "tel" | "email" | "text"; obrigatorio?: boolean; max?: number } = {}) => {
    const Entrada = extra.type === "email" ? EmailInput : "input";
    return (
    <div className="lead-campo">
      <label htmlFor={`lead-${id}`}>{rotulo}{extra.obrigatorio ? <span aria-hidden="true"> *</span> : null}</label>
      <Entrada id={`lead-${id}`} name={id} type={extra.type ?? "text"} autoComplete={extra.auto} inputMode={extra.inputMode} maxLength={extra.max ?? 120} value={f[id]} onChange={(e) => muda({ [id]: e.target.value })}
        aria-invalid={erros[id] ? true : undefined} aria-describedby={erros[id] ? `lead-${id}-erro` : undefined} data-testid={`lead-${id}`} />
      {erros[id] && <small className="lead-erro" id={`lead-${id}-erro`} role="alert">{erros[id]}</small>}
    </div>
    );
  };
  return (
    <main className="pesquisa-pub">
      <form className="pesquisa-card lead-form" onSubmit={(e) => { e.preventDefault(); void enviar(); }} noValidate data-testid="lead-form">
        <h1>{p.titulo}</h1>
        {p.texto && <p className="muted">{p.texto}</p>}
        {campo("nome", "Seu nome", { auto: "name", obrigatorio: true })}
        {campo("telefone", "Telefone / WhatsApp", { type: "tel", auto: "tel", inputMode: "tel", max: 30 })}
        {p.pedir_email && campo("email", "E-mail", { type: "email", auto: "email", inputMode: "email" })}
        {p.pedir_endereco && <>
          {campo("cidade", "Cidade", { auto: "address-level2" })}
          <div className="lead-linha">
            {campo("uf", "UF", { auto: "address-level1", max: 2 })}
            {campo("bairro", "Bairro")}
          </div>
        </>}
        {p.pedir_mensagem && (
          <div className="lead-campo">
            <label htmlFor="lead-mensagem">Mensagem</label>
            <textarea id="lead-mensagem" rows={4} maxLength={1000} value={f.mensagem} onChange={(e) => muda({ mensagem: e.target.value })} data-testid="lead-mensagem" />
          </div>
        )}
        <div className="lead-isca" aria-hidden="true">
          <label>Não preencha este campo<input name="site" tabIndex={-1} autoComplete="off" value={robo} onChange={(e) => setRobo(e.target.value)} data-testid="lead-isca" /></label>
        </div>
        <div className="lead-campo">
          <label className="lead-aceite">
            <input type="checkbox" checked={aceite} onChange={(e) => setAceite(e.target.checked)} aria-invalid={erros.consentimento ? true : undefined} aria-describedby={erros.consentimento ? "lead-consentimento-erro" : undefined} data-testid="lead-consentimento" />
            <span>{p.texto_consentimento}</span>
          </label>
          {erros.consentimento && <small className="lead-erro" id="lead-consentimento-erro" role="alert">{erros.consentimento}</small>}
        </div>
        {chave && <Suspense fallback={<div style={{ minHeight: 65 }} />}><Turnstile siteKey={chave} acao="lead" onToken={setDesafio} reiniciar={rodada} /></Suspense>}
        {aviso && <div className="pesquisa-aviso" role="alert" data-testid="lead-aviso">{aviso}</div>}
        <button className="btn primary" type="submit" disabled={enviando} data-testid="lead-enviar">{enviando ? "Enviando…" : "Enviar"}</button>
      </form>
    </main>
  );
}
