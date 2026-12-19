-- +goose Up
WITH catalog(old_label, new_label, interest) AS (
    VALUES ('Кофе', 'Лекции и встречи', 'coffee'),
           ('Настолки', 'Игры и квизы', 'board-games'),
           ('Прогулки', 'Экскурсии и прогулки', 'walks'),
           ('Спорт', 'Спорт и активный отдых', 'sports'),
           ('Музыка', 'Концерты', 'music'),
           ('Кино', 'Кино', 'cinema'),
           ('Книги', 'Лекции и встречи', 'books'),
           ('Выставки', 'Выставки и музеи', 'exhibitions')
)
UPDATE events.events e
SET tags = array_replace(e.tags, 'category:' || catalog.old_label, 'category:' || catalog.new_label)
           || CASE WHEN ('interest:' || catalog.interest) = ANY(e.tags) THEN ARRAY[]::text[]
                   ELSE ARRAY['interest:' || catalog.interest] END
FROM catalog
WHERE ('category:' || catalog.old_label) = ANY(e.tags)
  AND (catalog.old_label <> catalog.new_label OR NOT ('interest:' || catalog.interest) = ANY(e.tags));

-- +goose Down
-- Keep normalized tags and leave source tags available for a later reimport.
SELECT 1;
