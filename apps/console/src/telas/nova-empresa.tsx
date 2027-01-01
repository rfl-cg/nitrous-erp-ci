import { useRef, useState } from "react";
// as mesmas regras de e-mail e de consulta automática do ERP (arquivos sem dependências além do React)
import { emailValido } from "../../../web/src/lib/validacao.ts";
import { BLOCO_ENDERECO, cepCompleto, cepSaiu, cnpjCompleto, documentoSaiu } from "../../../web/src/lib/auto-consulta.ts";
import { useAutoConsulta } from "../../../web/src/lib/useAutoConsulta.ts";
import { useEscritor } from "../../../web/src/lib/useEscritor.ts";
import { EmailInput } from "../../../web/src/ui/EmailInput";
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
type ConsultaCEP = { logradouro: string; bairro: string; complemento: string; cidade: string; uf: string; codigo_ibge?: string };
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
  const [aviso, setAviso] = useState("");
  const [confirmando, setConfirmando] = useState(false);
  // ao trocar de passo, o botão focado some e o foco cairia fora do modal (o Esc deixaria de fechar): leva-o ao botão principal do passo
  const focarPasso = useRef(false);
  const receberFoco = (el: HTMLButtonElement | null) => {
    if (el && focarPasso.current) { focarPasso.current = false; el.focus(); }
  };
  const passo = (confirmar: boolean) => { focarPasso.current = true; setConfirmando(confirmar); };
  const set = (k: keyof Form) => (e: { target: { value: string } }) => {
    const v = e.target.value;
    setF((x) => ({ ...x, [k]: v }));
    if (k === "cnpj") (setAviso(""), consultaCnpj.digitou(v));
    else if (k === "cep") consultaCep.digitou(v);
  };

  // CNPJ e CEP se consultam sozinhos (CNPJ-62): só o que está vazio, ou veio da consulta anterior, é preenchido
  const fRef = useRef(f);
  fRef.current = f;
  const escritor = useEscritor<Form>(fRef, (m) => setF((x) => ({ ...x, ...m })));
  const consultaCnpj = useAutoConsulta<ConsultaCNPJ>({
    completo: cnpjCompleto,
    saiu: documentoSaiu,
    buscar: (chave) => get<ConsultaCNPJ>("/consultas/cnpj/" + chave),
    aoAchar: (c, chave) => {
      const { codigo_ibge, ...e } = c.endereco;
      const novo = { razao_social: c.razao_social, nome_fantasia: c.nome_fantasia, ...e, numero: e.numero ?? "", codigo_municipio: codigo_ibge ?? "" };
      escritor.preencher(novo, [BLOCO_ENDERECO]);
      setF((x) => ({ ...x, cnpj: formatarCnpj(chave) }));
    },
    aoSair: () => escritor.desfazer("documento"),
  });
  const consultaCep = useAutoConsulta<ConsultaCEP>({
    completo: cepCompleto,
    saiu: cepSaiu,
    buscar: (chave) => get<ConsultaCEP>("/consultas/cep/" + chave),
    aoAchar: (r, chave) => {
      if (cepCompleto(fRef.current.cep) !== chave) return;
      escritor.preencherCEP(r, (m) => (m.cidade !== undefined && r.codigo_ibge ? { ...m, codigo_municipio: r.codigo_ibge } : m));
    },
    aoFalhar: (_, chave) => {
      if (cepCompleto(fRef.current.cep) === chave) escritor.cepFalhou(chave);
    },
    aoSair: () => escritor.desfazer("cep"),
  });
  const estado = consultaCnpj.estado(f.cnpj);
  const buscando = estado.fase === "buscando";
  let situacao = aviso;
  if (estado.fase === "buscando") situacao = "Buscando na Receita…";
  else if (estado.fase === "falha") situacao = msgErro(estado.erro, "Não foi possível consultar o CNPJ agora. Preencha os dados manualmente.");
  else if (estado.fase === "achou") situacao = estado.dados.situacao ? `Dados da Receita preenchidos (situação cadastral: ${estado.dados.situacao}). Confira antes de criar.` : "Dados da Receita preenchidos. Confira antes de criar.";

  function consultar() {
    setAviso(consultaCnpj.consultar(f.cnpj) ? "" : "Informe o CNPJ completo (14 caracteres) para consultar.");
  }

  async function criar() {
    const e: Record<string, string> = {};
    if (f.razao_social.trim().length < 2) e.razao_social = "Informe a razão social.";
    if (f.cnpj.replace(/[^0-9A-Za-z]/g, "").length !== 14) e.cnpj = "Informe o CNPJ.";
    if (f.admin_nome.trim().length < 2) e.admin_nome = "Informe o nome do administrador.";
    if (!emailValido(f.admin_email)) e.admin_email = "Informe um e-mail válido.";
    if (!f.plano) e.plano = "Selecione o plano.";
    if (f.motivo.trim().length < 10) e.motivo = "Informe o motivo com pelo menos 10 caracteres.";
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
  const campo = (k: keyof Form, rotulo: string, extra: { classe?: string; placeholder?: string; tipo?: string; max?: number; foco?: boolean; autoComplete?: string } = {}) => {
    const Entrada = extra.tipo === "email" ? EmailInput : "input";
    return (
    <div className={`field${extra.classe ? " " + extra.classe : ""}`}>
      <label htmlFor={`ne-${k}`}>{rotulo}</label>
      <Entrada id={`ne-${k}`} className="in" type={extra.tipo ?? "text"} value={f[k]} onChange={set(k)} maxLength={extra.max} placeholder={extra.placeholder} data-foco={extra.foco ? true : undefined}
        autoComplete={extra.autoComplete ?? "off"} aria-invalid={erros[k] ? true : undefined} aria-describedby={erros[k] ? `ne-${k}-erro` : undefined} />
      {erroDo(k)}
    </div>
    );
  };

  const nomePlano = planos.find((p) => p.codigo === f.plano)?.nome ?? f.plano;
  if (confirmando) {
    return (
      <Camada aberta guardar tipo="modal" larga fechar={fechar} rotuloId="m-nova">
        <h2 id="m-nova">Nova empresa</h2>
        <p>Confira os dados antes de criar. Após a criação, o convite é enviado por e-mail à empresa imediatamente.</p>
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
    <Camada aberta guardar tipo="modal" larga fechar={fechar} rotuloId="m-nova">
      <h2 id="m-nova">Nova empresa</h2>
      <p>Cria a empresa, a primeira loja e o administrador. O administrador recebe um e-mail com o link para definir a senha.</p>

      <h3>Empresa</h3>
      <div className="frm2">
        <div className="field full">
          <label htmlFor="ne-cnpj">CNPJ</label>
          <span className="cnpj-linha">
            <input id="ne-cnpj" aria-describedby={erros.cnpj ? "ne-cnpj-erro" : undefined} className="in" value={f.cnpj} onChange={set("cnpj")} maxLength={18} placeholder="00.000.000/0000-00" inputMode="text" autoComplete="off" data-foco aria-invalid={erros.cnpj ? true : undefined} />
            <button type="button" className="btn" aria-busy={buscando} disabled={buscando} onClick={consultar}>Consultar CNPJ</button>
          </span>
          {erroDo("cnpj")}
          <span className="hint" role="status">{situacao}</span>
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
        <textarea className="ta" maxLength={300} value={f.motivo} onChange={set("motivo")} placeholder="Ex.: plano Pro contratado por telefone" aria-invalid={erros.motivo ? true : undefined} />
      </label>
      <div className="hint" style={erros.motivo ? { color: "var(--danger)" } : undefined}>{erros.motivo || "A ação é registrada na auditoria com a data, o seu usuário e o IP."}</div>
      {erro ? <div className="form-err" role="alert" style={{ marginTop: 8 }}>{erro}</div> : null}
      <div className="foot">
        <button className="btn" data-cancelar onClick={fechar}>Cancelar</button>
        <button ref={receberFoco} className="btn primary" aria-busy={ocupado} disabled={ocupado} onClick={criar}>Revisar e criar</button>
      </div>
    </Camada>
  );
}
