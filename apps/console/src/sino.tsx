import { useCallback, useEffect, useState } from "react";
import { get, post } from "./api";
import { relativo } from "./format";
import type { Sino as SinoDados } from "./tipos";
import { Camada, Icone, type Tom } from "./ui";

const TOM: Record<string, Tom> = { critico: "bad", atencao: "warn", info: "info" };

/** Sino do console: avisos para o dono (a queda do número do WhatsApp é o primeiro). Atualiza a cada minuto. */
export function Sino() {
  const [av, setAv] = useState<SinoDados>({ nao_lidos: 0, itens: [] });
  const [aberto, setAberto] = useState(false);
  const carregar = useCallback(() => void get<SinoDados>("/plataforma/sino").then(setAv).catch(() => {}), []);
  useEffect(() => {
    carregar();
    const t = setInterval(carregar, 60_000);
    return () => clearInterval(t);
  }, [carregar]);
  const marcar = () => void post<SinoDados>("/plataforma/sino/lidos").then(setAv).catch(() => {});
  return (
    <>
      <button className="icon-btn" style={{ position: "relative" }} onClick={() => { setAberto(true); carregar(); }} aria-label={av.nao_lidos > 0 ? `Avisos: ${av.nao_lidos} não lidos` : "Avisos"}>
        <Icone nome="bell" />
        {av.nao_lidos > 0 ? <span className="ct" style={{ position: "absolute", top: 2, right: 0, fontSize: 11, background: "var(--danger)", color: "#fff", borderRadius: 999, padding: "0 5px", fontWeight: 600 }} aria-hidden="true">{av.nao_lidos}</span> : null}
      </button>
      <Camada aberta={aberto} fechar={() => setAberto(false)} tipo="drawer" rotuloId="dr-avisos">
        <div className="dr-h">
          <div style={{ flex: 1 }}><h2 id="dr-avisos" style={{ fontSize: 18, fontWeight: 600 }}>Avisos</h2></div>
          <button className="icon-btn" onClick={() => setAberto(false)} aria-label="Fechar" data-foco><Icone nome="x" /></button>
        </div>
        <div className="dr-b">
          {av.itens.length === 0 ? <p className="note">Nenhum aviso por enquanto.</p> : (
            <ul className="list" style={{ margin: "0 -16px" }}>{av.itens.map((a) => (
              <li className="li" key={a.id} style={a.lido_em ? { opacity: 0.7 } : undefined}>
                <span className={`ico ${TOM[a.nivel] ?? ""}`}><Icone nome={a.nivel === "info" ? "check" : "alert"} tam={16} /></span>
                <div className="mid"><b>{a.titulo}</b><span style={{ display: "block", whiteSpace: "normal" }}>{a.detalhe}</span><span>{relativo(a.quando)}</span></div>
              </li>
            ))}</ul>
          )}
          {av.nao_lidos > 0 ? <button className="btn" onClick={marcar}>Marcar todos como lidos</button> : null}
        </div>
      </Camada>
    </>
  );
}
