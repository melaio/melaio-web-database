// Demo data for the Catalog connection: runs once, on an empty demo-mongo volume.
// Root user demo / demo (authSource admin); the app signs in with it.

const catalog = db.getSiblingDB('catalog');

catalog.categories.insertMany([
  { _id: 'keyboards', name: 'Keyboards', sort: 1 },
  { _id: 'displays', name: 'Displays', sort: 2 },
  { _id: 'desk', name: 'Desk & seating', sort: 3 },
  { _id: 'adapters', name: 'Adapters & cables', sort: 4 },
  { _id: 'audio-video', name: 'Audio & video', sort: 5 },
  { _id: 'storage', name: 'Storage', sort: 6 },
]);

catalog.products.insertMany([
  { sku: 'KB-001', name: 'Mechanical keyboard', category: 'keyboards', price_cents: 8900, stock: 42, rating: 4.6, tags: ['wireless', 'rgb'] },
  { sku: 'MS-002', name: 'Wireless mouse', category: 'adapters', price_cents: 3500, stock: 120, rating: 4.2, tags: ['ergonomic'] },
  { sku: 'MN-003', name: '27-inch monitor', category: 'displays', price_cents: 24900, stock: 18, rating: 4.7, tags: ['4k'] },
  { sku: 'MN-004', name: '34-inch ultrawide', category: 'displays', price_cents: 51900, stock: 7, rating: 4.8, tags: ['ultrawide'] },
  { sku: 'LP-005', name: 'Laptop stand', category: 'desk', price_cents: 4200, stock: 64, rating: 4.1, tags: ['aluminium'] },
  { sku: 'CH-006', name: 'Ergonomic chair', category: 'desk', price_cents: 32900, stock: 12, rating: 4.5, tags: ['mesh'] },
  { sku: 'DK-007', name: 'Standing desk', category: 'desk', price_cents: 45900, stock: 9, rating: 4.4, tags: ['electric'] },
  { sku: 'HD-008', name: 'USB-C hub', category: 'adapters', price_cents: 5900, stock: 75, rating: 4.0, tags: ['7-in-1'] },
  { sku: 'HP-011', name: 'Noise-cancelling headset', category: 'audio-video', price_cents: 11900, stock: 24, rating: 4.6, tags: ['anc'] },
  { sku: 'SS-012', name: 'Portable SSD 1 TB', category: 'storage', price_cents: 10900, stock: 40, rating: 4.7, tags: ['usb-c'] },
]);

catalog.reviews.insertMany([
  { sku: 'KB-001', author: 'linh@example.com', stars: 5, body: 'Typing feels great, the RGB is subtle.', at: new Date('2026-11-02T10:00:00Z') },
  { sku: 'KB-001', author: 'nam@example.com', stars: 4, body: 'Solid build; wish the cable were longer.', at: new Date('2026-11-08T14:30:00Z') },
  { sku: 'MS-002', author: 'an@example.com', stars: 4, body: 'Comfortable for a full day.', at: new Date('2026-10-21T09:15:00Z') },
  { sku: 'MN-003', author: 'emma@example.com', stars: 5, body: 'Colours are accurate out of the box.', at: new Date('2026-10-30T16:45:00Z') },
  { sku: 'MN-004', author: 'kenji@example.com', stars: 5, body: 'The extra width is worth it.', at: new Date('2026-11-11T11:00:00Z') },
  { sku: 'CH-006', author: 'mai@example.com', stars: 4, body: 'Back support is excellent.', at: new Date('2026-09-18T08:20:00Z') },
  { sku: 'HD-008', author: 'sofia@example.com', stars: 3, body: 'Gets warm under load.', at: new Date('2026-11-01T19:10:00Z') },
  { sku: 'HP-011', author: 'liam@example.com', stars: 5, body: 'Calls are finally quiet.', at: new Date('2026-11-14T12:05:00Z') },
  { sku: 'SS-012', author: 'huy@example.com', stars: 5, body: 'Fast and tiny.', at: new Date('2026-10-05T07:40:00Z') },
]);

catalog.products.createIndex({ sku: 1 }, { unique: true });
