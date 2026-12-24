import { useRef, useState } from "react";
// a mesma regra de e-mail do ERP (arquivo sem dependências)
import { emailValido } from "../../../web/src/lib/validacao.ts";
import { msgErro, get, post } from "../api";
import { cnpj as formatarCnpj } from "../format";
import type { EmpresaDetalhe } from "../tipos";
import { Camada, useToast } from "../ui";

// EMP-03: «Nova empresa». Os dados públicos do CNPJ vêm da consulta que o ERP já usa (/consultas/cnpj); o administrador recebe um convite por
// e-mail com o link para escolher a senha. Toda criação pede motivo e entra no registro de auditoria do console.

type ConsultaCNPJ = {
  razao_social: string; nome_fantasia: string; situacao: string;
  endereco: { cep: string; logradouro: string; numero?: string; complemento: string; bairro: string; cidade: string; uf: string; codigo_ibge?: string };
};
type Plano = { codigo: string; nome: string };

const VAZIO = {
  razao_social: "", nome_fantasia: "", cnpj: "", loja: "", ie: "", crt: "1", cep: "", logradouro: "", numero: "", complemento: "", bairro: "", cidade: "", uf: "", codigo_municipio: "",
  plano: "", teste_dias: "", admin_nome: "", admin_email: "", motivo: "",
};
type Form = typeof VAZIO;

export function ModalNovaEmpresa({ planos, testeDias, fechar, feito }: { planos: Plano[]; testeDias?: number; fechar: () => void; feito: (d: EmpresaDetalhe) => void }) {
  const toast = useToast();
  const [f, setF] = useState<Form>({ ...VAZIO, plano: planos[0]?.codigo ?? "" });
  const [erros, setErros] = useState<Record<string, string>>({});
  const [erro, setErro] = useState("");
  const [ocupado, setOcupado] = useState(false);
  const [buscando, setBuscando] = useState(false);
  const [aviso, setAviso] = useState("");
  const [confirmando, setConfirmando] = useState(false);
  // ao trocar de passo, o botão focado some e o foco cairia fora do modal (o Esc deixaria de fechar): leva-o ao botão principal do passo
  const focarPasso = useRef(false);
  const receberFoco = (el: HTMLButtonElement | null) => {
    if (el && focarPasso.current) { focarPasso.current = false; el.focus(); }
  };
  const passo = (confirmar: boolean) => { focarPasso.current = true; setConfirmando(confirmar); };
  const set = (k: keyof Form) => (e: { target: { value: string } }) => setF((x) => ({ ...x, [k]: e.target.value }));

  async function consultar() {
    setAviso("");
    const dig = f.cnpj.replace(/[^0-9A-Za-z]/g, "");
    if (dig.length !== 14) { setAviso("Digite o CNPJ completo (14 caracteres) para consultar."); return; }
    setBuscando(true);
    try {
      const c = await get<ConsultaCNPJ>("/consultas/cnpj/" + dig);
      const e = c.endereco;
      setF((x) => ({
        ...x, cnpj: formatarCnpj(dig), razao_social: c.razao_social || x.razao_social, nome_fantasia: c.nome_fantasia || x.nome_fantasia,
        cep: e.cep || x.cep, logradouro: e.logradouro || x.logradouro, numero: e.numero || x.numero, complemento: e.complemento || x.complemento,
        bairro: e.bairro || x.bairro, cidade: e.cidade || x.cidade, uf: e.uf || x.uf, codigo_municipio: e.codigo_ibge || x.codigo_municipio,
      }));
      setAviso(c.situacao ? `Dados da Receita preenchidos (situação cadastral: ${c.situacao}). Confira antes de criar.` : "Dados da Receita preenchidos. Confira antes de criar.");
    } catch (e) {
      setAviso(msgErro(e, "Não foi possível consultar o CNPJ agora. Preencha os dados à mão."));
    } finally {
      setBuscando(false);
    }
  }

  async function criar() {
    const e: Record<string, string> = {};
    if (f.razao_social.trim().length < 2) e.razao_social = "Informe a razão social.";
    if (f.cnpj.replace(/[^0-9A-Za-z]/g, "").length !== 14) e.cnpj = "Informe o CNPJ.";
    if (f.admin_nome.trim().length < 2) e.admin_nome = "Informe o nome do administrador.";
    if (!emailValido(f.admin_email)) e.admin_email = "Informe um e-mail válido.";
    if (!f.plano) e.plano = "Escolha o plano.";
    if (f.motivo.trim().length < 10) e.motivo = "Escreva o motivo com pelo menos 10 caracteres.";
    setErros(e);
    setErro("");
    if (Object.keys(e).length) return;
    passo(true);
  }

  async function confirmar() {
    setOcupado(true);
    try {
      const corpo: Record<string, unknown> = { ...f, crt: Number(f.crt), motivo: f.motivo.trim() };
      corpo.teste_dias = f.teste_dias ? Number(f.teste_dias) : 0;
      const d = await post<EmpresaDetalhe>("/plataforma/empresas", corpo);
      toast("Empresa criada e convite enviado");
      feito(d);
    } catch (x) {
      setErro(msgErro(x, "Não foi possível criar a empresa."));
      passo(false);
    } finally {
      setOcupado(false);
    }
  }

  // o <label> cobre só o título: com o erro (ou o botão do CNPJ) dentro dele, o nome do campo para o leitor de tela levaria o texto junto
  const erroDo = (k: keyof Form) => (erros[k] ? <span className="hint" id={`ne-${k}-erro`} style={{ color: "var(--danger)" }}>{erros[k]}</span> : null);
  const campo = (k: keyof Form, rotulo: string, extra: { classe?: string; placeholder?: string; tipo?: string; max?: number; foco?: boolean; autoComplete?: string } = {}) => (
    <div className={`field${extra.classe ? " " + extra.classe : ""}`}>
      <label htmlFor={`ne-${k}`}>{rotulo}</label>
      <input id={`ne-${k}`} className="in" type={extra.tipo ?? "text"} value={f[k]} onChange={set(k)} maxLength={extra.max} placeholder={extra.placeholder} data-foco={extra.foco ? true : undefined}
        autoComplete={extra.autoComplete ?? "off"} aria-invalid={erros[k] ? true : undefined} aria-describedby={erros[k] ? `ne-${k}-erro` : undefined} />
      {erroDo(k)}
    </div>
  );

  const nomePlano = planos.find((p) => p.codigo === f.plano)?.nome ?? f.plano;
  if (confirmando) {
    return (
      <Camada aberta tipo="modal" larga fechar={fechar} rotuloId="m-nova">
        <h2 id="m-nova">Nova empresa</h2>
        <p>Confira os dados antes de criar. Depois de criada, a empresa recebe o convite por e-mail na hora.</p>
        <dl className="kv resumo" data-testid="resumo-nova-empresa">
          <dt>Razão social</dt><dd>{f.razao_social.trim()}</dd>
          <dt>CNPJ</dt><dd className="mono">{formatarCnpj(f.cnpj.replace(/[^0-9A-Za-z]/g, ""))}</dd>
          <dt>Empresa / loja</dt><dd>{f.nome_fantasia.trim() || f.razao_social.trim()} / {f.loja.trim() || f.nome_fantasia.trim() || f.razao_social.trim()}</dd>
          <dt>Cidade</dt><dd>{f.cidade ? `${f.cidade}${f.uf ? "/" + f.uf.toUpperCase() : ""}` : "—"}</dd>
          <dt>Plano</dt><dd>{nomePlano}</dd>
          <dt>Teste</dt><dd>{f.teste_dias ? `${f.teste_dias} dias` : testeDias ? `${testeDias} dias (padrão)` : "padrão da plataforma"}</dd>
          <dt>Administrador</dt><dd>{f.admin_nome.trim()} · {f.admin_email.trim()}</dd>
          <dt>Motivo</dt><dd>{f.motivo.trim()}</dd>
        </dl>
        {erro ? <div className="form-err" role="alert" style={{ marginTop: 8 }}>{erro}</div> : null}
        <div className="foot">
          <button className="btn" disabled={ocupado} onClick={() => passo(false)}>Voltar e editar</button>
          <button ref={receberFoco} className="btn primary" data-foco aria-busy={ocupado} disabled={ocupado} onClick={confirmar}>Confirmar criação</button>
        </div>
      </Camada>
    );
  }

  return (
    <Camada aberta tipo="modal" larga fechar={fechar} rotuloId="m-nova">
      <h2 id="m-nova">Nova empresa</h2>
      <p>Cria a empresa, a primeira loja e o administrador. Ele recebe um e-mail com o link para escolher a senha.</p>

      <h3>Empresa</h3>
      <div className="frm2">
        <div className="field full">
          <label htmlFor="ne-cnpj">CNPJ</label>
          <span className="cnpj-linha">
            <input id="ne-cnpj" aria-describedby={erros.cnpj ? "ne-cnpj-erro" : undefined} className="in" value={f.cnpj} onChange={set("cnpj")} maxLength={18} placeholder="00.000.000/0000-00" inputMode="text" autoComplete="off" data-foco aria-invalid={erros.cnpj ? true : undefined} />
            <button type="button" className="btn" aria-busy={buscando} disabled={buscando} onClick={consultar}>Consultar CNPJ</button>
          </span>
          {erroDo("cnpj")}
          {aviso ? <span className="hint" role="status">{aviso}</span> : null}
        </div>
        {campo("razao_social", "Razão social", { classe: "full", max: 120 })}
        {campo("nome_fantasia", "Nome fantasia (nome no sistema)", { max: 120, placeholder: "Padrão: a razão social" })}
        {campo("loja", "Primeira loja", { max: 120, placeholder: "Padrão: o nome da empresa" })}
      </div>

      <h3>Dados fiscais mínimos</h3>
      <div className="frm2">
        {campo("ie", "Inscrição estadual", { max: 20 })}
        <label className="field">Regime tributário
          <select className="sel" value={f.crt} onChange={set("crt")}>
            <option value="1">Simples Nacional</option><option value="2">Simples Nacional (excesso de sublimite)</option><option value="3">Regime normal</option>
          </select>
        </label>
        {campo("cep", "CEP", { max: 9 })}
        {campo("logradouro", "Logradouro", { max: 120 })}
        {campo("numero", "Número", { max: 20 })}
        {campo("bairro", "Bairro", { max: 60 })}
        {campo("cidade", "Cidade", { max: 60 })}
        {campo("uf", "UF", { max: 2 })}
      </div>

      <h3>Plano e teste</h3>
      <div className="frm2">
        <label className="field">Plano
          <select className="sel" value={f.plano} onChange={set("plano")} aria-invalid={erros.plano ? true : undefined}>
            {planos.map((p) => <option key={p.codigo} value={p.codigo}>{p.nome}</option>)}
          </select>
        </label>
        {campo("teste_dias", "Dias de teste", { tipo: "number", placeholder: testeDias ? `Padrão: ${testeDias}` : "Padrão da plataforma", max: 2 })}
      </div>

      <h3>Administrador</h3>
      <div className="frm2">
        {campo("admin_nome", "Nome", { max: 120, autoComplete: "off" })}
        {campo("admin_email", "E-mail (recebe o convite)", { tipo: "email", autoComplete: "off" })}
      </div>

      <label className="field">Motivo (obrigatório, mín. 10 caracteres)
        <textarea className="ta" maxLength={300} value={f.motivo} onChange={set("motivo")} placeholder="Ex.: cliente fechou o plano Pro por telefone" aria-invalid={erros.motivo ? true : undefined} />
      </label>
      <div className="hint" style={erros.motivo ? { color: "var(--danger)" } : undefined}>{erros.motivo || "Fica no registro de auditoria com a data, o seu usuário e o IP."}</div>
      {erro ? <div className="form-err" role="alert" style={{ marginTop: 8 }}>{erro}</div> : null}
      <div className="foot">
        <button className="btn" onClick={fechar}>Cancelar</button>
        <button ref={receberFoco} className="btn primary" aria-busy={ocupado} disabled={ocupado} onClick={criar}>Revisar e criar</button>
      </div>
    </Camada>
  );
}
