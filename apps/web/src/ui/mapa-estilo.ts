// Estilo vetorial do Nitrous (MAPA-01): as cores do app sobre os «flavors» do Protomaps (@protomaps/basemaps, BSD-3-Clause), claro e escuro.
// Valores da prévia aprovada (design/mapa-proprio-preview.html). Fontes e sprites ficam em /mapa (public), sem depender de rede externa.
import { layers, namedFlavor, type Flavor } from "@protomaps/basemaps";
import type { GeoJSONSourceSpecification, StyleSpecification } from "maplibre-gl";

/** GeoJSON que o MapLibre aceita numa fonte (o namespace global `GeoJSON` deixou de existir sem o @types/geojson). */
export type DadosGeo = Exclude<GeoJSONSourceSpecification["data"], string>;

export type TemaMapa = "light" | "dark";

const ESCURO = {      background: "#0a0a0c", earth: "#1c1c21", water: "#10202f", ocean_label: "#6f8aa6",
      park_a: "#1b241f", park_b: "#1b241f", wood_a: "#1a211d", wood_b: "#1a211d", scrub_a: "#1d211d", scrub_b: "#1d211d", sand: "#212124", beach: "#232326",
      hospital: "#201a1b", industrial: "#1a1a1d", school: "#1c1a1b", pedestrian: "#1b1b1e", aerodrome: "#1a1a1d", runway: "#2a2a30", zoo: "#19201c", military: "#1b1b1d", glacier: "#1b1b1e",
      buildings: "#24242b", other: "#2a2a31", minor_service: "#2c2c33", minor_a: "#34343c", minor_b: "#34343c", link: "#3a3a43", major: "#44444e", highway: "#50505b",
      minor_service_casing: "#1c1c21", minor_casing: "#1c1c21", link_casing: "#1c1c21", major_casing_early: "#16161a", major_casing_late: "#16161a", highway_casing_early: "#101013", highway_casing_late: "#101013",
      bridges_minor: "#34343c", bridges_link: "#3a3a43", bridges_major: "#44444e", bridges_highway: "#50505b", bridges_other: "#2a2a31",
      bridges_minor_casing: "#101012", bridges_link_casing: "#101012", bridges_major_casing: "#101012", bridges_highway_casing: "#101012", bridges_other_casing: "#101012",
      railway: "#3b3b43", boundaries: "#4a4a54",
      roads_label_minor: "#8f8f99", roads_label_minor_halo: "#131316", roads_label_major: "#b9b9c2", roads_label_major_halo: "#131316",
      subplace_label: "#9a9aa4", subplace_label_halo: "#131316", city_label: "#e3e3e8", city_label_halo: "#0a0a0c", state_label: "#6f6f79", state_label_halo: "#0a0a0c",
      country_label: "#8f8f99", address_label: "#8f8f99", address_label_halo: "#131316"
    };
const CLARO = {      background: "#e6e6ea", earth: "#f1f1f3", water: "#cddbea", ocean_label: "#5b7490",
      park_a: "#e1eadf", park_b: "#e1eadf", wood_a: "#dae5d8", wood_b: "#dae5d8", scrub_a: "#e6ebe0", scrub_b: "#e6ebe0", sand: "#ecebe4", beach: "#efece0",
      hospital: "#f1e4e4", industrial: "#e9e9ed", school: "#ebe6e2", pedestrian: "#eeeef0", aerodrome: "#e8e8ec", runway: "#dcdce2", zoo: "#e1eadf", military: "#e8e8ea", glacier: "#f1f1f3",
      buildings: "#e4e4e9", other: "#f9f9fa", minor_service: "#fbfbfc", minor_a: "#ffffff", minor_b: "#ffffff", link: "#ffffff", major: "#ffffff", highway: "#ffffff",
      minor_service_casing: "#e3e3e8", minor_casing: "#e0e0e6", link_casing: "#d6d6dc", major_casing_early: "#d2d2d8", major_casing_late: "#d2d2d8", highway_casing_early: "#bdbdc6", highway_casing_late: "#bdbdc6",
      bridges_minor: "#ffffff", bridges_link: "#ffffff", bridges_major: "#ffffff", bridges_highway: "#ffffff", bridges_other: "#f9f9fa",
      bridges_minor_casing: "#d6d6dc", bridges_link_casing: "#d2d2d8", bridges_major_casing: "#c4c4cc", bridges_highway_casing: "#b3b3bd", bridges_other_casing: "#d6d6dc",
      railway: "#b9b9c2", boundaries: "#a1a1aa",
      roads_label_minor: "#6b6b75", roads_label_minor_halo: "#ffffff", roads_label_major: "#4a4a53", roads_label_major_halo: "#ffffff",
      subplace_label: "#6b6b75", subplace_label_halo: "#f6f6f7", city_label: "#0e0e11", city_label_halo: "#f6f6f7", state_label: "#9a9aa4", state_label_halo: "#f6f6f7",
      country_label: "#6b6b75", address_label: "#6b6b75", address_label_halo: "#ffffff"
    };

const LANDCOVER = {
  dark: { grassland: "#1a231e", barren: "#201f1d", urban_area: "#1c1c21", farmland: "#1c211d", glacier: "#1f1f23", scrub: "#1d211d", forest: "#18211c" },
  light: { grassland: "#e8efe5", barren: "#f1eee5", urban_area: "#f1f1f3", farmland: "#ebf0e6", glacier: "#f1f1f3", scrub: "#e9eee3", forest: "#dde8da" },
};
const POIS = {
  dark: { blue: "#7fa9c4", green: "#6fae8a", lapis: "#7f97e0", pink: "#c78bb2", red: "#d58a98", slategray: "#9c97b0", tangerine: "#d49a73", turquoise: "#6fb8c0" },
  light: { blue: "#4d86a6", green: "#4f8f6a", lapis: "#5870c4", pink: "#b0678f", red: "#b86478", slategray: "#7a7491", tangerine: "#b8743f", turquoise: "#3f9ca6" },
};

export function flavor(tema: TemaMapa): Flavor {
  const base = namedFlavor(tema === "dark" ? "dark" : "light");
  return { ...base, ...(tema === "dark" ? ESCURO : CLARO), landcover: LANDCOVER[tema], pois: POIS[tema] } as Flavor;
}

/** Cores do trajeto: o laranja do app e a borda que o separa do mapa. */
export const COR_TRAJETO = { light: { acc: "#e5500f", casing: "#ffffff", raio: "#1f5fcc" }, dark: { acc: "#ee5d22", casing: "#131316", raio: "#7fb0ff" } } as const;

export const ATRIBUICAO_VETOR = '<a href="https://protomaps.com" target="_blank" rel="noopener">Protomaps</a> © <a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noopener">OpenStreetMap</a>';

export type DadosMapa = { trajeto: DadosGeo; raio: DadosGeo };
const VAZIO: DadosMapa = { trajeto: { type: "FeatureCollection", features: [] }, raio: { type: "FeatureCollection", features: [] } };

/** `dados` entra no próprio estilo: ao trocar o tema o MapLibre compara os estilos e zeraria o trajeto e o raio se eles viessem vazios. */
export function estiloVetor(tema: TemaMapa, pmtilesUrl: string, origem: string, dados: DadosMapa = VAZIO): StyleSpecification {
  const cor = COR_TRAJETO[tema];
  return {
    version: 8,
    glyphs: `${origem}/mapa/fonts/{fontstack}/{range}.pbf`,
    sprite: `${origem}/mapa/sprites/v4/${tema}`,
    sources: {
      protomaps: { type: "vector", url: `pmtiles://${pmtilesUrl}`, attribution: ATRIBUICAO_VETOR },
      trajeto: { type: "geojson", data: dados.trajeto },
      raio: { type: "geojson", data: dados.raio },
    },
    layers: [
      ...layers("protomaps", flavor(tema), { lang: "pt" }),
      { id: "raio-fundo", type: "fill", source: "raio", paint: { "fill-color": cor.raio, "fill-opacity": 0.14 } },
      { id: "raio-borda", type: "line", source: "raio", paint: { "line-color": cor.raio, "line-width": 2, "line-dasharray": [3, 2] } },
      { id: "trajeto-casing", type: "line", source: "trajeto", layout: { "line-cap": "round", "line-join": "round" }, paint: { "line-color": cor.casing, "line-width": ["interpolate", ["linear"], ["zoom"], 5, 4, 12, 9, 17, 14] } },
      { id: "trajeto", type: "line", source: "trajeto", layout: { "line-cap": "round", "line-join": "round" }, paint: { "line-color": cor.acc, "line-width": ["interpolate", ["linear"], ["zoom"], 5, 2, 12, 5, 17, 8], "line-opacity": 0.95 } },
    ],
  };
}
