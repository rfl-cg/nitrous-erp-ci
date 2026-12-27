import { useQuery } from "@tanstack/react-query";
import { Info, Warning, Wrench, X } from "@phosphor-icons/react";
import { useState } from "react";
import { api, comRenovacao } from "../lib/session";
import "./avisos-plataforma.css";
import { FUSO_BRASILIA, fmtDiaHora } from "../lib/datas";
import { gravar, ler } from "../lib/armazenamento";

/**
 * CD-14: faixa com os avisos que o dono da plataforma publicou para esta empresa (manutenção programada, novidades).
 * Carregada sob demanda (lazy) e só com a lista de avisos em vigor; cada pessoa dispensa o aviso neste navegador.
 */
const chaveDispensa = (id: string) => `nitrous:aviso-plataforma:${id}`;
const dispensado = (id: string) => ler("local", chaveDispensa(id)) === "1";

const ICONE = { info: Info, atencao: Warning, manutencao: Wrench } as const;

export default function AvisosPlataforma() {
  const [fora, setFora] = useState<string[]>([]);
  // erro-silencioso: aviso opcional da plataforma; sem resposta não há o que mostrar e a tela segue normal (nenhuma decisão depende dele)
  const { data } = useQuery({
    queryKey: ["avisos-plataforma"],
    queryFn: () => comRenovacao(() => api.call(api.client.GET("/avisos-plataforma"))),
    staleTime: 5 * 60_000,
    refetchInterval: 10 * 60_000,
    retry: false,
  });
  const lista = (data ?? []).filter((a) => !fora.includes(a.id) && !dispensado(a.id));
  if (lista.length === 0) return null;
  return (
    <div className="avp-lista" role="region" aria-label="Avisos da plataforma">
      {lista.map((a) => {
        const Ic = ICONE[a.nivel as keyof typeof ICONE] ?? Info;
        return (
          <div key={a.id} className={`avp avp-${a.nivel}`} role={a.nivel === "info" ? "status" : "alert"}>
            <Ic className="ic" aria-hidden />
            <div className="avp-txt"><b>{a.titulo}</b> <span>{a.texto}</span> <small>até {fmtDiaHora(a.termina_em, FUSO_BRASILIA)}</small></div>
            <button type="button" className="icon-btn" aria-label={`Dispensar aviso: ${a.titulo}`} onClick={() => {
              gravar("local", chaveDispensa(a.id), "1"); // sem armazenamento: vale só até recarregar
              setFora((f) => [...f, a.id]);
            }}>
              <X className="ic" />
            </button>
          </div>
        );
      })}
    </div>
  );
}
