UPDATE OR IGNORE photos SET photo_country = 'by' WHERE photo_country = 'BY';
UPDATE OR IGNORE albums SET album_country = 'by' WHERE album_country = 'BY';
UPDATE OR IGNORE folders SET folder_country = 'by' WHERE folder_country = 'BY';
UPDATE OR IGNORE auth_users_details SET user_country = 'by' WHERE user_country = 'BY';
UPDATE OR IGNORE countries SET id = 'by', country_name = 'Belarus', country_slug = 'belarus' WHERE id = 'BY';
DELETE FROM countries WHERE id = 'BY' AND EXISTS (SELECT 1 FROM countries WHERE id = 'by');
