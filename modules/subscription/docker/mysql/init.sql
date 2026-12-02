CREATE DATABASE IF NOT EXISTS `subscription` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;
CREATE USER IF NOT EXISTS 'subscription'@'%' IDENTIFIED BY 'subscription';
GRANT ALL PRIVILEGES ON `subscription`.* TO 'subscription'@'%';
