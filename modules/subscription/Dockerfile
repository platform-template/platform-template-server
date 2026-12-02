# Build locally first: mise run //modules/subscription:build
FROM gcr.io/distroless/base-debian12:nonroot
COPY dist/subscription /subscription
EXPOSE 8081 8082
ENTRYPOINT ["/subscription"]
CMD ["service"]
