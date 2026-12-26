import { Check, Star, X } from "@phosphor-icons/react";
import { useEffect, useState } from "react";
import { IconSwap } from "../ui/IconSwap";
import { Camada } from "./Camada";
import type { LayoutsResposta } from "./tipos";

/** «Meus layouts»: abrir, tornar padrão e excluir os da pessoa; abrir os modelos prontos por perfil. */
export function Layouts({ open, onClose, dados, ativo, onAbrir, onExcluir, onPadrao }: {
  open: boolean; onClose: () => void; dados: LayoutsResposta | undefined; ativo: string;
  onAbrir: (id: string) => void; onExcluir: (id: string) => void; onPadrao: (id: string, padrao: boolean) => void;
}) {
  const meus = dados?.layouts ?? [], modelos = dados?.modelos ?? [];
  return (
    <Camada open={open} onClose={onClose} titulo="Meus layouts" rodape={<button type="button" className="btn" onClick={onClose}>Fechar</button>}>
      <div className="pn-sec">
        <h3>Salvos por mim</h3>
        {meus.length === 0 && <div className="pn-sub">Você ainda não salvou nenhum. Personalize um modelo e toque em Salvar.</div>}
        {meus.map((l) => {
          const padrao = dados?.padrao === l.id;
          return (
            <div className="pn-lay" key={l.id} data-layout={l.id}>
              <div className="tx">{l.nome}{padrao && <> <span className="pn-badge ok">Padrão</span></>}{ativo === `meu:${l.id}` && <> <span className="pn-badge gray">Aberto</span></>}<small>{l.itens.length} widgets</small></div>
              <button type="button" className="btn" onClick={() => onAbrir(`meu:${l.id}`)}>Abrir</button>
              <button type="button" className="icon-btn" aria-pressed={padrao} aria-label={padrao ? `Deixar de abrir ${l.nome} ao entrar` : `Abrir ${l.nome} sempre ao entrar`} onClick={() => onPadrao(l.id, !padrao)}><IconSwap on={padrao} a={<Star className="ic" />} b={<Star className="ic" weight="fill" />} /></button>
              <button type="button" className="icon-btn" aria-label={`Excluir ${l.nome}`} onClick={() => onExcluir(l.id)}><X className="ic" /></button>
            </div>
          );
        })}
      </div>
      <div className="pn-sec">
        <h3>Modelos prontos</h3>
        {modelos.map((m) => (
          <div className="pn-lay" key={m.id} data-modelo={m.id}>
            <div className="tx">{m.nome}{ativo === `modelo:${m.id}` && <> <span className="pn-badge gray">Aberto</span></>}<small>Modelo pronto, não editável: ao personalizar, vira uma cópia sua</small></div>
            <button type="button" className="btn" onClick={() => onAbrir(`modelo:${m.id}`)}>Abrir</button>
          </div>
        ))}
      </div>
      <div className="pn-sub">O layout padrão é o que abre quando você entra. Cada pessoa tem os seus; ninguém vê o dos outros.</div>
    </Camada>
  );
}

/** Salvar: nome, «abrir sempre este layout» e, quando já é um layout seu, «Atualizar» ou «Salvar como novo». */
export function SalvarLayout({ open, onClose, nomeInicial, existente, padraoInicial, ocupado, erro, onSalvar }: {
  open: boolean; onClose: () => void; nomeInicial: string; existente: boolean; padraoInicial: boolean; ocupado: boolean; erro?: string;
  onSalvar: (p: { nome: string; padrao: boolean; novo: boolean }) => void;
}) {
  const [nome, setNome] = useState(nomeInicial), [padrao, setPadrao] = useState(padraoInicial);
  useEffect(() => { if (open) { setNome(nomeInicial); setPadrao(padraoInicial); } }, [open, nomeInicial, padraoInicial]);
  const valido = nome.trim().length > 0 && nome.trim().length <= 40;
  const rodape = (
    <div className="pn-camfoot" style={{ width: "100%" }}>
      <button type="button" className="btn" onClick={onClose}>Voltar</button>
      {existente && <button type="button" className="btn" disabled={!valido || ocupado} onClick={() => onSalvar({ nome: nome.trim(), padrao, novo: true })}>Salvar como novo</button>}
      <button type="button" className="btn primary" data-testid="pn-salvar-confirmar" disabled={!valido || ocupado} onClick={() => onSalvar({ nome: nome.trim(), padrao, novo: false })}><Check className="ic" />{existente ? "Atualizar" : "Salvar"}</button>
    </div>
  );
  return (
    <Camada open={open} onClose={onClose} titulo="Salvar layout" rodape={rodape}>
      <div className="pn-sec">
        <h3>Nome</h3>
        <input className="pn-txt" aria-label="Nome do layout" maxLength={40} value={nome} onChange={(e) => setNome(e.target.value)} onKeyDown={(e) => { if (e.key === "Enter" && valido && !ocupado) onSalvar({ nome: nome.trim(), padrao, novo: false }); }} />
        {erro && <div className="pn-sub pn-perigo" role="alert">{erro}</div>}
      </div>
      <label className="pn-sw"><input type="checkbox" checked={padrao} onChange={(e) => setPadrao(e.target.checked)} />Abrir sempre este layout ao entrar</label>
    </Camada>
  );
}
