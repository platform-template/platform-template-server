CREATE DATABASE IF NOT EXISTS `registration` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;
CREATE USER IF NOT EXISTS 'registration'@'%' IDENTIFIED BY 'registration';
GRANT ALL PRIVILEGES ON `registration`.* TO 'registration'@'%';
