// CEL-01: a casca do celular chega junto com a tela. `lazyRouteComponent` (o mesmo do Shell) desenha sem suspender quando o
// pedaço já baixou; com `React.lazy` o React segura a revelação do `Suspense`, e o alto e a barra apareciam depois da página.
// Fica fora de `shell/` porque o roteador o importa: aqui só há a carga preguiçosa, a casca continua em pedaço próprio.
import { lazyRouteComponent } from "@tanstack/react-router";

export const CascaCelular = lazyRouteComponent(() => import("./shell/celular/CascaCelular"));

/** No celular, baixa a casca já; no computador e no tablet não faz nada. Falha de carga aparece quando a casca for desenhada. */
export const carregarCasca = () => (document.documentElement.dataset.ui === "celular" ? CascaCelular.preload?.() : undefined);
