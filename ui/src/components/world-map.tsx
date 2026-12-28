import { geoNaturalEarth1, geoPath } from "d3-geo";
import type { GeometryCollection, Topology } from "topojson-specification";
import { feature } from "topojson-client";
import land from "world-atlas/land-110m.json";
import type { Result } from "../types.ts";

const projection = geoNaturalEarth1().fitSize([900, 440], { type: "Sphere" });
const topology = land as unknown as Topology<{ land: GeometryCollection }>;
const outline = geoPath(projection)(feature(topology, topology.objects.land)) ?? "";

/** Where recipients opened the link from, by IP address. */
export default function WorldMap({ results }: { results: Result[] }) {
  const places = new Map<string, { at: [number, number]; ip: string; n: number }>();
  for (const r of results) {
    if (!r.latitude && !r.longitude) continue;
    const at = projection([r.longitude, r.latitude]);
    if (!at) continue;
    const p = places.get(r.ip) ?? { at, ip: r.ip, n: 0 };
    p.n++;
    places.set(r.ip, p);
  }
  return (
    <svg class="map" viewBox="0 0 900 440" role="img" aria-label={`Map of ${places.size} locations`}>
      <path d={outline} />
      {[...places.values()].map((p) => <circle key={p.ip} cx={p.at[0]} cy={p.at[1]} r={3 + Math.sqrt(p.n)}><title>{`${p.ip}: ${p.n}`}</title></circle>)}
    </svg>
  );
}
