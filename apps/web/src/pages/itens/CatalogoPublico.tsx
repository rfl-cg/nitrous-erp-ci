import type { Schemas } from "@nitrous/api-client";
import { FilePdf, Package, WhatsappLogo } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { useEffect, useMemo, useState } from "react";
import { brl, dataBR } from "../../lib/format";
import { linkWeb } from "../../lib/links";
import { semAcento } from "../../lib/texto";
import { chamarPublico, clientePublico, linkSemDocumento } from "../../lib/publico";
import { CartaoLinkPublico } from "../../ui/CartaoLinkPublico";
import { ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { Spinner } from "../../ui/ui";
import "./catalogo.css";
import { ComMicrofone } from "../../ui/Microfone";

type Catalogo = Schemas["CatalogoPublico"];

/** Catálogo que o cliente abre pelo link (sem login, só leitura): foto, código, unidade, preço e «disponível». */
export function CatalogoPublicoPagina({ token }: { token: string }) {
  const [q, setQ] = useState("");
  const base = `/v1/publico/catalogo/${encodeURIComponent(token)}`;
  const r = useQuery({
    queryKey: ["catalogo-publico", token],
    queryFn: () => chamarPublico(clientePublico.GET("/publico/catalogo/{token}", { params: { path: { token } } })),
    retry: false,
  });
  useEffect(() => {
    if (r.data) document.title = `${r.data.nome || "Catálogo de produtos"} · ${r.data.empresa}`;
  }, [r.data]);

  const grupos = useMemo(() => {
    const termo = semAcento(q.trim());
    const mapa = new Map<string, Catalogo["itens"]>();
    for (const it of r.data?.itens ?? []) {
      if (termo && !semAcento(`${it.nome} ${it.codigo}`).includes(termo)) continue;
      const g = it.grupo || "Outros produtos";
      mapa.set(g, [...(mapa.get(g) ?? []), it]);
    }
    return [...mapa.entries()];
  }, [r.data, q]);

  if (r.isLoading) return <Spinner />;
  // DUP-89: 404, 410 e o token cortado (422) são o cartão do link; outra falha (rede, 500, 429) tem «Tentar de novo»
  if (estadoDaLista(r, false) === "erro" && !linkSemDocumento(r.error))
    return (
      <div className="catp">
        <ErroCarregar q={r} oque="o catálogo" />
      </div>
    );
  if (!r.data)
    return (
      <div className="catp" data-testid="catalogo-nao-encontrado">
        <CartaoLinkPublico erro={r.error} texto="Este catálogo expirou, foi desativado ou o endereço está incompleto. Solicite um novo link a quem enviou." />
      </div>
    );
  const c = r.data;
  const total = grupos.reduce((n, [, l]) => n + l.length, 0);
  return (
    <main className="catp" data-testid="catalogo-publico">
      <header className="catp-topo">
        <h1>{c.nome || "Catálogo de produtos"}</h1>
        <p>
          {c.empresa}
          {c.tabela ? ` · Tabela ${c.tabela}` : ""} · Preços de {dataBR(c.gerado_em)}
          {c.valido_ate ? ` · válido até ${dataBR(c.valido_ate)}` : ""}
        </p>
        {c.contato && (
          <div className="catp-contato">
            <strong>{c.contato.nome}</strong>
            {linkWeb(c.contato.whatsapp_url) && (
              <a className="btn primary" href={linkWeb(c.contato.whatsapp_url)} target="_blank" rel="noopener noreferrer">
                <WhatsappLogo className="ic" />
                Contatar pelo WhatsApp
              </a>
            )}
          </div>
        )}
      </header>
      <div className="catp-barra">
        <ComMicrofone soNavegador aoTexto={setQ}>
          <input className="catp-busca" type="search" value={q} onChange={(e) => setQ(e.target.value)} placeholder="Buscar produto ou código" aria-label="Buscar produto ou código" />
        </ComMicrofone>
        <a className="btn" href={`${base}/pdf`} target="_blank" rel="noopener noreferrer">
          <FilePdf className="ic" />
          Baixar PDF
        </a>
      </div>
      {total === 0 ? (
        <p className="catp-vazio">{q ? "Nenhum produto com esse nome ou código." : "Nenhum produto neste catálogo."}</p>
      ) : (
        grupos.map(([g, itens]) => (
          <section key={g} aria-label={g}>
            <h2 className="catp-grupo">{g}</h2>
            <ul className="catp-itens">
              {itens.map((it) => (
                <li key={it.codigo + it.nome} className="catp-item" data-testid="catalogo-item">
                  <span className="catp-foto">
                    {it.foto_id ? <img src={`${base}/foto/${it.foto_id}?w=160`} alt="" loading="lazy" width={72} height={72} /> : <Package className="ic" aria-hidden />}
                  </span>
                  <span className="catp-nome">
                    <strong>{it.nome}</strong>
                    <span className="mono">{it.codigo}</span>
                  </span>
                  <span className="catp-preco">
                    <b>{it.preco ? brl(it.preco) : "Consulte o preço"}</b>
                    {it.unidade && <small>por {it.unidade}</small>}
                    <span className={`status catp-disp ${it.disponivel ? "s-ok" : "s-wait"}`}>{it.disponivel ? "Disponível" : "Indisponível"}</span>
                  </span>
                </li>
              ))}
            </ul>
          </section>
        ))
      )}
      {c.truncado && <p className="catp-aviso">Mostrando os primeiros {c.itens.length} de {c.total_itens} produtos. Solicite ao vendedor a lista completa.</p>}
      <p className="catp-aviso">Preços e disponibilidade sujeitos a alteração sem aviso.</p>
    </main>
  );
}
