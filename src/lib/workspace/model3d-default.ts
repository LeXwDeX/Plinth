import { pickDefaultOffering, type OfferingWire } from '@/lib/agent-offerings';
import { IMAGE_TO_3D } from '@/lib/workspace/model-picker';

/**
 * #810: the image-to-3D Offering 转 3D runs when the person has picked none, by the rule the server uses
 * (`pickDefaultOffering` follows `chat.PreferredOffering`: the default, else the recommended, else the first
 * available). It only tells whether any 3D model is available; the model the turn runs is decided and reported by
 * the server. Null while the Offerings are loading or none is available.
 */
export function defaultImageTo3DOffering(offeringsByCapability: Record<string, OfferingWire[]> | undefined): OfferingWire | null {
  return pickDefaultOffering(offeringsByCapability?.[IMAGE_TO_3D] ?? []);
}
