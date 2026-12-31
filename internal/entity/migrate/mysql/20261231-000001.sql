UPDATE IGNORE photos SET photo_country = 'by' WHERE photo_country = 'BY';
UPDATE IGNORE albums SET album_country = 'by' WHERE album_country = 'BY';
UPDATE IGNORE folders SET folder_country = 'by' WHERE folder_country = 'BY';
UPDATE IGNORE auth_users_details SET user_country = 'by' WHERE user_country = 'BY';
UPDATE IGNORE countries SET id = 'by', country_name = 'Belarus', country_slug = 'belarus' WHERE id = 'BY';
DELETE IGNORE c FROM countries c JOIN countries b ON b.id = 'by' WHERE c.id = 'BY';
