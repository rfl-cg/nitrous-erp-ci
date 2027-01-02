import { useCallback, useEffect, useState } from "react";
import { chamar, get, msgErro, post, put } from "../api";
import { num } from "../format";
import { Camada, Estado, Icone, useCarga, useToast } from "../ui";
import { Marca } from "./planos-form";
import type { CorreioBloqueio, CorreioConfiguracao, CorreioEndereco, CorreioModelo } from "./correio.tipos";

// Gaveta de «Gerenciar endereços»: nome e assinatura dos três endereços, remetentes bloqueados e modelos de mensagem.
// Endereços novos não são criados aqui: a caixa de cada um depende da regra de encaminhamento no provedor do domínio.

const API = "/plataforma/correio";
const MOTIVO_MINIMO = 10;

export function Gerenciar({ aberta, fechar, config, aoMudar }: { aberta: boolean; fechar: () => void; config: CorreioConfiguracao; aoMudar: () => void }) {
  // só pergunta antes de fechar quando algum bloco tem alteração ainda não salva
  const [sujos, setSujos] = useState<Record<string, boolean>>({});
  const marcar = useCallback<Marcar>((k, v) => setSujos((s) => (!!s[k] === v ? s : { ...s, [k]: v })), []);
  return (
    <Camada aberta={aberta} fechar={fechar} tipo="drawer" rotuloId="cm-gerenciar" guardar={Object.values(sujos).some(Boolean)}>
      <div className="dr-h">
        <h2 id="cm-gerenciar" className="cm-dr-titulo">Endereços de e-mail da empresa</h2>
        <button type="button" className="icon-btn" onClick={fechar} aria-label="Fechar" data-foco data-cancelar><Icone nome="x" /></button>
      </div>
      <div className="dr-b cm-gerenciar">
        <section aria-labelledby="cm-g-end">
          <h3 id="cm-g-end">Endereços e assinaturas</h3>
          {config.enderecos.map((e) => <Endereco key={e.id} e={e} aoMudar={aoMudar} marcar={marcar} />)}
        </section>
        <Bloqueios marcar={marcar} />
        <Modelos marcar={marcar} />
      </div>
    </Camada>
  );
}

type Marcar = (chave: string, sujo: boolean) => void;

function useSujo(marcar: Marcar, chave: string, sujo: boolean) {
  useEffect(() => {
    marcar(chave, sujo);
    return () => marcar(chave, false);
  }, [marcar, chave, sujo]);
}

/** Um envio por vez, com o erro do servidor no próprio bloco. */
function useEnvio() {
  const toast = useToast();
  const [erro, setErro] = useState("");
  const [ocupado, setOcupado] = useState(false);
  async function enviar(fn: () => Promise<unknown>, ok: string) {
    setErro("");
    setOcupado(true);
    try {
      await fn();
      toast(ok);
      return true;
    } catch (e) {
      setErro(msgErro(e, "Não foi possível salvar."));
      return false;
    } finally {
      setOcupado(false);
    }
  }
  return { erro, ocupado, enviar };
}

const Erro = ({ texto }: { texto: string }) => (texto ? <div className="form-err" role="alert">{texto}</div> : null);

function Endereco({ e, aoMudar, marcar }: { e: CorreioEndereco; aoMudar: () => void; marcar: Marcar }) {
  const [nome, setNome] = useState(e.nome);
  const [assinatura, setAssinatura] = useState(e.assinatura);
  const [ativo, setAtivo] = useState(e.ativo);
  const { erro, ocupado, enviar } = useEnvio();
  useSujo(marcar, e.id, nome !== e.nome || assinatura !== e.assinatura || ativo !== e.ativo);
  return (
    <form className="cm-bloco" onSubmit={async (ev) => {
      ev.preventDefault();
      if (await enviar(() => put(`${API}/enderecos/${e.id}`, { nome: nome.trim(), assinatura, ativo }), "Endereço salvo")) aoMudar();
    }}>
      <b className="cm-end">{e.endereco}</b>
      <label className="field">Nome do endereço<input className="in" required maxLength={80} value={nome} onChange={(ev) => setNome(ev.target.value)} /></label>
      <label className="field">Assinatura<textarea className="ta" maxLength={2000} value={assinatura} onChange={(ev) => setAssinatura(ev.target.value)} /></label>
      <Marca marcado={ativo} mudar={setAtivo}>Endereço ativo</Marca>
      <Erro texto={erro} />
      <button type="submit" className="btn sm" aria-label={`Salvar endereço ${e.endereco}`} disabled={ocupado || !nome.trim()}>Salvar endereço</button>
    </form>
  );
}

function Bloqueios({ marcar }: { marcar: Marcar }) {
  const l = useCarga(() => get<CorreioBloqueio[]>(`${API}/bloqueios`), []);
  const [remetente, setRemetente] = useState("");
  const [motivo, setMotivo] = useState("");
  const { erro, ocupado, enviar } = useEnvio();
  useSujo(marcar, "bloqueio", remetente !== "" || motivo !== "");
  return (
    <section aria-labelledby="cm-g-blo">
      <h3 id="cm-g-blo">Remetentes bloqueados</h3>
      <Estado c={l}>{(itens) => itens.length === 0 ? <p className="muted">Nenhum remetente bloqueado.</p> : (
        <ul className="cm-itens">{itens.map((b) => (
          <li key={b.id}>
            <span className="cm-mid"><b>{b.remetente}</b><span>{b.motivo}{b.recusadas ? ` · ${num(b.recusadas)} ${b.recusadas === 1 ? "mensagem recusada" : "mensagens recusadas"}` : ""}</span></span>
            <button type="button" className="btn sm" aria-label={`Desbloquear ${b.remetente}`} disabled={ocupado}
              onClick={async () => { if (await enviar(() => chamar("DELETE", `${API}/bloqueios/${b.id}`), "Remetente desbloqueado")) l.recarregar(); }}>Desbloquear</button>
          </li>
        ))}</ul>
      )}</Estado>
      <form className="cm-bloco" onSubmit={async (ev) => {
        ev.preventDefault();
        if (await enviar(() => post(`${API}/bloqueios`, { remetente: remetente.trim(), motivo: motivo.trim() }), "Remetente bloqueado")) {
          setRemetente("");
          setMotivo("");
          l.recarregar();
        }
      }}>
        <label className="field">Endereço ou domínio a bloquear<input className="in" required maxLength={320} spellCheck={false} autoComplete="off" placeholder="nome@exemplo.com ou @exemplo.com" value={remetente} onChange={(ev) => setRemetente(ev.target.value)} /></label>
        <label className="field">Motivo do bloqueio (mín. 10 caracteres)<input className="in" maxLength={300} autoComplete="off" value={motivo} onChange={(ev) => setMotivo(ev.target.value)} /></label>
        <Erro texto={erro} />
        <button type="submit" className="btn sm" disabled={ocupado || !remetente.trim() || motivo.trim().length < MOTIVO_MINIMO}>Bloquear endereço</button>
      </form>
    </section>
  );
}

const VAZIO = { id: "", nome: "", assunto: "", texto: "" };

function Modelos({ marcar }: { marcar: Marcar }) {
  const l = useCarga(() => get<CorreioModelo[]>(`${API}/modelos`), []);
  const [m, setM] = useState<CorreioModelo>(VAZIO);
  const { erro, ocupado, enviar } = useEnvio();
  const salvo = l.dados?.find((x) => x.id === m.id) ?? VAZIO;
  useSujo(marcar, "modelo", m.nome !== salvo.nome || m.assunto !== salvo.assunto || m.texto !== salvo.texto);
  const campo = (k: "nome" | "assunto" | "texto") => ({ value: m[k], onChange: (ev: { target: { value: string } }) => setM({ ...m, [k]: ev.target.value }) });
  return (
    <section aria-labelledby="cm-g-mod">
      <h3 id="cm-g-mod">Modelos de mensagem</h3>
      <Estado c={l}>{(itens) => itens.length === 0 ? <p className="muted">Nenhum modelo de mensagem cadastrado.</p> : (
        <ul className="cm-itens">{itens.map((x) => (
          <li key={x.id}>
            <span className="cm-mid"><b>{x.nome}</b><span>{x.assunto || "Sem assunto definido"}</span></span>
            <button type="button" className="btn sm" aria-label={`Editar modelo ${x.nome}`} onClick={() => setM(x)}>Editar modelo</button>
            <button type="button" className="btn sm danger" aria-label={`Excluir modelo ${x.nome}`} disabled={ocupado}
              onClick={async () => { if (await enviar(() => chamar("DELETE", `${API}/modelos/${x.id}`), "Modelo excluído")) { if (m.id === x.id) setM(VAZIO); l.recarregar(); } }}>Excluir modelo</button>
          </li>
        ))}</ul>
      )}</Estado>
      <form className="cm-bloco" onSubmit={async (ev) => {
        ev.preventDefault();
        const corpo = { nome: m.nome.trim(), assunto: m.assunto.trim(), texto: m.texto };
        if (await enviar(() => (m.id ? put(`${API}/modelos/${m.id}`, corpo) : post(`${API}/modelos`, corpo)), "Modelo salvo")) {
          setM(VAZIO);
          l.recarregar();
        }
      }}>
        <label className="field">Nome do modelo<input className="in" required maxLength={80} autoComplete="off" {...campo("nome")} /></label>
        <label className="field">Assunto do modelo (opcional)<input className="in" maxLength={200} autoComplete="off" {...campo("assunto")} /></label>
        <label className="field">Texto do modelo<textarea className="ta" required maxLength={20000} {...campo("texto")} /></label>
        <Erro texto={erro} />
        <div className="cm-acoes">
          <button type="submit" className="btn sm" disabled={ocupado || !m.nome.trim() || !m.texto.trim()}>{m.id ? "Salvar modelo" : "Criar modelo"}</button>
          {m.id ? <button type="button" className="btn sm" onClick={() => setM(VAZIO)}>Cancelar edição</button> : null}
        </div>
      </form>
    </section>
  );
}
