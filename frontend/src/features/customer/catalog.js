// DEMO CATALOGUE. The backend has no restaurant or menu API, so names, menus,
// prices and photos below are frontend demo content, shown with a visible
// "Demo catalogue" label. Each demo restaurant is bound by position to a REAL
// restaurant actor created by the evaluator hook, and every order placed from
// it is a real backend order (real id, status, payment, dispatch, tracking).
// Nothing here claims ratings, delivery times or distances: the backend does
// not provide them and all hook restaurants share one coordinate.
// Photos: Unsplash License, credited in public/photos/CREDITS.md.

export const CUISINES = ["Pizza", "Ramen", "Biryani", "Burgers", "Salads"];

export const RESTAURANTS = [
  {
    slug: "forno-verde",
    name: "Forno Verde",
    cuisine: "Pizza",
    blurb: "Wood-fired pizza with slow-proved dough.",
    photo: "/photos/pizza-pesto.webp",
    photoAlt: "Pizza with pesto and fresh basil on a wooden board",
    menu: [
      { id: "fv-margherita", name: "Margherita", desc: "San Marzano tomato, fior di latte, basil.", priceCents: 34900, veg: true, photo: "/photos/pizza-margherita.webp", photoAlt: "Margherita pizza with basil leaves" },
      { id: "fv-pesto", name: "Basil pesto", desc: "Pesto, mozzarella, cherry tomato, pine nuts.", priceCents: 39900, veg: true },
      { id: "fv-diavola", name: "Diavola", desc: "Tomato, mozzarella, spicy salami, chilli oil.", priceCents: 44900, veg: false },
      { id: "fv-garlic", name: "Garlic knots (6)", desc: "Brushed with herb butter.", priceCents: 14900, veg: true },
      { id: "fv-tiramisu", name: "Tiramisu", desc: "Espresso-soaked sponge, mascarpone.", priceCents: 19900, veg: true },
    ],
  },
  {
    slug: "noodle-lantern",
    name: "Noodle Lantern",
    cuisine: "Ramen",
    blurb: "Long-simmered broths and hand-pulled noodles.",
    photo: "/photos/ramen-pork.webp",
    photoAlt: "Bowl of pork ramen with egg and spring onion",
    menu: [
      { id: "nl-tonkotsu", name: "Tonkotsu ramen", desc: "Pork bone broth, chashu, ajitama egg.", priceCents: 42900, veg: false },
      { id: "nl-shoyu-veg", name: "Garden shoyu ramen", desc: "Soy broth, tofu, greens, mushrooms.", priceCents: 36900, veg: true, photo: "/photos/ramen-veg.webp", photoAlt: "Vegetable ramen with tofu and greens" },
      { id: "nl-gyoza", name: "Pan-fried gyoza (5)", desc: "Chicken and cabbage, ponzu dip.", priceCents: 22900, veg: false },
      { id: "nl-edamame", name: "Salted edamame", desc: "Steamed, flaky salt.", priceCents: 12900, veg: true },
    ],
  },
  {
    slug: "saffron-courtyard",
    name: "Saffron Courtyard",
    cuisine: "Biryani",
    blurb: "Dum biryani sealed and cooked in the pot.",
    photo: "/photos/biryani.webp",
    photoAlt: "Biryani served in a copper pot",
    menu: [
      { id: "sc-chicken", name: "Chicken dum biryani", desc: "Basmati, saffron, fried onion, raita.", priceCents: 32900, veg: false },
      { id: "sc-veg", name: "Vegetable biryani", desc: "Seasonal vegetables, mint, raita.", priceCents: 27900, veg: true },
      { id: "sc-feast", name: "Courtyard feast for two", desc: "Biryani, kebabs, salan and dessert.", priceCents: 79900, veg: false, photo: "/photos/thali-spread.webp", photoAlt: "Spread of biryani and side dishes" },
      { id: "sc-phirni", name: "Phirni", desc: "Chilled rice pudding, pistachio.", priceCents: 11900, veg: true },
    ],
  },
  {
    slug: "griddle-and-bun",
    name: "Griddle & Bun",
    cuisine: "Burgers",
    blurb: "Smashed patties on toasted potato buns.",
    photo: "/photos/burger-lettuce.webp",
    photoAlt: "Burger with lettuce, tomato and cheese",
    menu: [
      { id: "gb-classic", name: "Classic smash", desc: "Two patties, cheese, pickles, house sauce.", priceCents: 29900, veg: false, photo: "/photos/burger-plate.webp", photoAlt: "Burger served on a plate" },
      { id: "gb-crispy", name: "Crispy paneer burger", desc: "Spiced paneer, slaw, chipotle mayo.", priceCents: 26900, veg: true },
      { id: "gb-fries", name: "Skin-on fries", desc: "Rosemary salt.", priceCents: 12900, veg: true },
      { id: "gb-shake", name: "Salted caramel shake", desc: "Thick and cold.", priceCents: 17900, veg: true },
    ],
  },
  {
    slug: "green-ledger",
    name: "Green Ledger",
    cuisine: "Salads",
    blurb: "Big bowls built on grains, greens and legumes.",
    photo: "/photos/salad-chickpea.webp",
    photoAlt: "Chickpea salad bowl with vegetables",
    menu: [
      { id: "gl-chickpea", name: "Roast chickpea bowl", desc: "Chickpeas, quinoa, cucumber, tahini.", priceCents: 28900, veg: true },
      { id: "gl-garden", name: "Market garden salad", desc: "Leaves, radish, beet, citrus dressing.", priceCents: 24900, veg: true, photo: "/photos/salad-veg.webp", photoAlt: "Fresh vegetable salad" },
      { id: "gl-chicken", name: "Grilled chicken bowl", desc: "Herb chicken, farro, greens, yoghurt.", priceCents: 33900, veg: false },
      { id: "gl-lemonade", name: "Mint lemonade", desc: "Fresh lime, mint.", priceCents: 9900, veg: true },
    ],
  },
];

export function bySlug(slug) {
  return RESTAURANTS.find((r) => r.slug === slug) || null;
}

// restaurantActor binds a demo restaurant to the real restaurant actor at the
// same index in the demo cohort, or null when the cohort has too few.
export function restaurantActor(demo, slug) {
  const idx = RESTAURANTS.findIndex((r) => r.slug === slug);
  const list = (demo?.identities || []).filter((i) => i.role === "restaurant");
  return idx >= 0 && list[idx] ? list[idx] : null;
}

export function restaurantForActor(demo, actorId) {
  const list = (demo?.identities || []).filter((i) => i.role === "restaurant");
  const idx = list.findIndex((i) => i.id === actorId);
  return idx >= 0 ? RESTAURANTS[idx] || null : null;
}
